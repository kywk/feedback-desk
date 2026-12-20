// Package repairworker drives one trusted plan notification. It never scans
// the workspace for unrelated jobs or turns a recovered lease into a send.
package repairworker

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/corgi"
	"collie/internal/platform"
	"collie/internal/queue"
	"collie/internal/repair"
	"collie/internal/source"
	"collie/internal/workflow"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type target struct {
	Delivery                                      *projectGrant
	Directory, Locator, Branch, Approval, Summary string
	DiffRefs                                      []string
}
type config struct {
	ReviewerPrincipal                                                                string
	ReviewSummary                                                                    string
	Plan                                                                             repair.Key
	Binding, Provider, Definition, Instruction, InstructionRevision, Alias, Currency string
	Origin, Parent, Journal, Key                                                     string
	PublicKey                                                                        ed25519.PublicKey
	Version, Tokens, Cost                                                            int64
	Deadline                                                                         time.Time
	Proofs                                                                           workflow.Pins
	Targets                                                                          map[string]target
}
type worker struct {
	review          *ReviewGates
	latest          atomic.Pointer[repair.Evidence]
	cfg             config
	revision, owner string
	scope           platform.Scope
	store           repair.Store
	job             queue.Job
}

func private(path string, dir bool) bool {
	f, err := os.Lstat(path)
	return err == nil && filepath.IsAbs(path) && f.Mode().Perm()&0077 == 0 && (dir && f.IsDir() || !dir && f.Mode().IsRegular())
}
func valid(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u.Version() == 7 && u.Variant() == uuid.RFC4122 && u.String() == id
}

var digest = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var segment = regexp.MustCompile("^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,199}$")

func (c config) valid(review bool) bool {
	if review && (strings.TrimSpace(c.ReviewSummary) == "" || len([]rune(c.ReviewSummary)) > 2048) {
		return false
	}
	for _, id := range []string{c.Plan.Ticket, c.Plan.Run, c.Plan.Plan, c.Binding, c.Provider, c.Definition, c.Instruction} {
		if !valid(id) {
			return false
		}
	}
	for id, p := range c.Proofs {
		if !valid(id) || !digest.MatchString(p) {
			return false
		}
	}
	seen := map[string]bool{}
	for id, t := range c.Targets {
		if review {
			if !valid(id) || !valid(t.Approval) || strings.TrimSpace(t.Locator) == "" || t.Branch == "" || len(t.DiffRefs) != 0 || t.Summary != "" || t.Directory != "" {
				return false
			}
			continue
		}
		if t.Delivery != nil || c.ReviewerPrincipal != "" || len(t.DiffRefs) == 0 {
			return false
		}
		for _, ref := range t.DiffRefs {
			if !segment.MatchString(ref) || seen[ref] {
				return false
			}
			seen[ref] = true
		}
		if !valid(id) || !valid(t.Approval) || !filepath.IsAbs(t.Directory) || t.Branch == "" || strings.TrimSpace(t.Summary) == "" || len([]rune(t.Summary)) > 2048 {
			return false
		}
	}
	return digest.MatchString(c.Plan.Digest) && len(c.Targets) > 0 && len(c.Proofs) > 0 && c.Version > 0 && c.Tokens > 0 && c.Cost > 0 && !c.Deadline.IsZero() && c.InstructionRevision != "" && c.Currency != "" && segment.MatchString(c.Alias) && strings.HasPrefix(c.Origin, "https://") && private(c.Journal, true) && strings.TrimSpace(c.Key) != "" && !strings.ContainsAny(c.Key, "\r\n")
}
func Run(ctx context.Context, scope source.Scope, path, mode string, s repair.Sandbox, r repair.Runner) error {
	if mode != "recover" && (mode != "execute" || s == nil || r == nil) {
		return repair.ErrStopped
	}
	return run(ctx, scope, path, mode, s, r, "")
}
func run(ctx context.Context, scope source.Scope, path, mode string, s repair.Sandbox, r repair.Runner, root string) error {
	if scope.Pool == nil || !private(path, false) {
		return repair.ErrStopped
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	w := &worker{revision: fmt.Sprintf("%x", sha256.Sum256(b)), owner: uuid.Must(uuid.NewV7()).String()}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&w.cfg) != nil || d.Decode(new(any)) != io.EOF || !w.cfg.valid(mode == "review") {
		return agent.ErrInvalid
	}
	if !valid(scope.Org) || !valid(scope.Workspace) || !valid(scope.User) || w.scope.OrganizationID.Scan(scope.Org) != nil || w.scope.WorkspaceID.Scan(scope.Workspace) != nil || w.scope.UserID.Scan(scope.User) != nil {
		return agent.ErrInvalid
	}
	q := queue.Store{Scope: scope, TTL: 30 * time.Second, Limit: 1, MaxAttempts: 1}
	w.store = repair.Store{Queue: q, Approval: w.cfg.Proofs.Reviews(), Fetch: w.fetch, Route: w.route, Executor: w, Sandbox: s, Runner: r}
	if mode == "review" {
		if err := w.bindReview(scope, root, path); err != nil {
			return err
		}
		if !w.review.Ready() {
			return repair.ErrStopped
		}
	}
	gateway, err := corgi.Restore(w.gateway())
	if err != nil && mode != "recover" {
		return err
	}
	auth, err := authority.New(w.check, func(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
		if gateway == nil {
			return authority.Receipt{}, agent.ErrDenied
		}
		return gateway.Authenticate(ctx, tx, t, ref)
	})
	if err != nil {
		return err
	}
	w.store.Agents = agent.Store{DB: scope.Pool, Auth: auth}
	k := w.cfg.Plan
	var state string
	err = q.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select f.state from workflow_runs f join tickets t on t.id=f.ticket_id
 join repair_plans p on p.run_id=f.id join source_bindings b on b.id=t.binding_id
 join users u on u.id=scope_id('app.user_id') join organization_members o on o.user_id=u.id
 join workspace_members m on m.member_id=o.id and m.workspace_id=t.workspace_id
 where f.id=$1 and t.id=$2 and p.id=$3 and p.digest=$4 and b.id=$5 and b.kind='builtin'
 and u.kind='service' and u.disabled_at is null and o.state='active' and m.state='active'
 and exists(select from member_roles where member_id=m.id and role='developer')
 and p.version=(select max(version) from repair_plans where run_id=f.id)`, k.Run, k.Ticket, k.Plan, k.Digest, w.cfg.Binding).Scan(&state)
	})
	if err != nil {
		return err
	}
	if mode == "recover" {
		return w.recover(ctx)
	}
	if !time.Now().Before(w.cfg.Deadline) {
		return agent.ErrDenied
	}
	if w.review != nil {
		if state != "running" {
			return repair.ErrStopped
		}
		if err = w.claim(ctx, "review"); err != nil {
			return err
		}
		return w.processReview(ctx)
	}
	switch state {
	case "paused":
		if err = w.store.Start(ctx, k); err != nil {
			return err
		}
	case "running": // A crash after Start may have left an untouched pending job.
	default:
		return repair.ErrStopped
	}
	if err = w.claim(ctx, "repair"); err != nil {
		return err
	}
	return w.store.Process(ctx, w.job)
}

// Claim is workspace-wide in R7. Use the same capacity lock and lease
// counters, narrowing eligibility before the update (including attempt zero).
func (w *worker) claim(ctx context.Context, stage string) error {
	q, k := w.store.Queue, w.cfg.Plan
	j := queue.Job{Stage: stage, Ticket: k.Ticket, Owner: w.owner}
	err := q.Within(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select id from workspaces where id=$1 for share", q.Workspace); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1,0))", q.Workspace); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `update work_items j set state='leased',lease_owner=$1,lease_until=clock_timestamp()+$2::bigint*interval '1 microsecond',
 lease_token=j.lease_token+1,attempts=j.attempts+1
 from workflow_runs f join tickets t on t.id=f.ticket_id join ticket_versions v on v.id=f.version_id and v.ticket_id=t.id
 join repair_plans p on p.run_id=f.id
 where j.run_id=f.id and f.id=$3 and t.id=$4 and t.binding_id=$5 and p.id=$6 and p.digest=$7
 and p.version=(select max(version) from repair_plans where run_id=f.id)
 and f.state='running' and t.phase=$9 and t.control='active' and t.current_revision=v.revision
 and j.stage=$9 and j.dedup_key='ticket:'||v.id||':'||$9 and j.state='pending' and j.attempts=0
 and j.available_at<=clock_timestamp() and (select count(*) from work_items where state='leased' and lease_until>clock_timestamp())<$8
 returning j.id::text,v.id::text,v.source_revision,j.writer_epoch,j.attempts,j.lease_token,j.lease_until`, j.Owner, q.TTL.Microseconds(), k.Run, k.Ticket, w.cfg.Binding, k.Plan, k.Digest, q.Limit, stage).Scan(&j.ID, &j.Version, &j.Revision, &j.Epoch, &j.Attempts, &j.Token, &j.Until)
	})
	if err == nil {
		w.job = j
	}
	return err
}

func (w *worker) recover(ctx context.Context) error {
	q, k := w.store.Queue, w.cfg.Plan
	j := queue.Job{Ticket: k.Ticket, Stage: "repair"}
	var state string
	err := q.Within(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select j.id::text,f.version_id::text,j.writer_epoch,j.lease_token,f.state
 from work_items j join workflow_runs f on f.id=j.run_id
 where f.id=$1 and j.stage='repair' and j.dedup_key='ticket:'||f.version_id||':repair'
 and (f.state='cancelled' or f.state='running' and (j.state='reconciling' or j.state='leased' and j.lease_until<=clock_timestamp()))
 for update of j`, k.Run).Scan(&j.ID, &j.Version, &j.Epoch, &j.Token, &state)
		if err != nil || state == "cancelled" {
			return err
		}
		_, err = tx.Exec(ctx, `update work_items set state='reconciling',lease_owner=null,lease_until=null,last_error='lease_expired' where id=$1 and state='leased'`, j.ID)
		return err
	})
	if err != nil {
		return err
	}
	if state != "cancelled" {
		if err = w.store.Stop(ctx, k, j); err != nil {
			return err
		}
	}
	return w.store.Cleanup(ctx, j)
}
