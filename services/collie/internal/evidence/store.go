// Package evidence keeps host callbacks private until a fresh Gateway release.
package evidence

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrDenied   = errors.New("evidence unavailable")
	ErrConflict = errors.New("conflicting callback")
	ErrStorage  = errors.New("private evidence storage failed")
	id          = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$")
	ref         = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:/-]{0,511}$")
	hostRef     = regexp.MustCompile("^collie/[a-z2-7]{32}$")
)

// Binding comes from the original dispatch and its Gateway attempt.
type Binding struct {
	OrganizationID, ProjectID, WorkspaceID, GatewayProjectID, UserID, KeyLineage string
	TaskID, AttemptID, TicketRef, InputRevision, Role                            string
	LeaseVersion                                                                 int64
}

type Task struct {
	Binding
	Status, ResultRef, Mode string
	ExpiresAt               time.Time
}

// Check must verify current source and caller permissions, revision and manifest,
// then fetch Task as the original user and key lineage. Never use a cached Task.
// Return an error on outage or rejection. The caller maps outages to HTTP 503.
type Check func(context.Context, Binding) (Task, error)

type Receipt struct {
	ResultRef string `json:"result_ref"`
}

type backend interface {
	put(context.Context, string, string) error
	get(context.Context, string, int64) (string, error)
	close() error
}

type Store struct {
	db      *sql.DB
	objects backend
	check   Check
}

func (s *Store) Close() error { return s.objects.close() }

func digest(output string) string {
	sum := sha256.Sum256([]byte(output))
	return hex.EncodeToString(sum[:])
}

func (b Binding) valid() bool {
	for _, v := range []string{b.OrganizationID, b.ProjectID, b.KeyLineage, b.TicketRef, b.InputRevision} {
		if strings.TrimSpace(v) == "" || !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
			return false
		}
	}
	for _, v := range []string{b.WorkspaceID, b.GatewayProjectID, b.UserID, b.TaskID, b.AttemptID} {
		if !id.MatchString(v) {
			return false
		}
	}
	return b.LeaseVersion > 0 && (b.Role == "pm" || b.Role == "rd" || b.Role == "reviewer" || b.Role == "qa")
}

func denied(ctx context.Context, reason string) error {
	slog.WarnContext(ctx, "evidence denied", "reason", reason)
	return ErrDenied
}

func (s *Store) authorize(ctx context.Context, b Binding, mode string) (Task, error) {
	if s.check == nil || !b.valid() {
		return Task{}, denied(ctx, "invalid scope")
	}
	task, err := s.check(ctx, b)
	if err != nil {
		slog.WarnContext(ctx, "evidence denied", "reason", "authorization or Gateway check failed")
		return Task{}, err
	}
	if task.Binding != b || task.Mode != mode {
		return Task{}, denied(ctx, "dispatch mismatch")
	}
	return task, nil
}

const lookup = `SELECT result_ref, output_sha256, byte_count FROM public.evidence_receipts
 WHERE organization_id=$1 AND project_id=$2 AND workspace_id=$3 AND gateway_project_id=$4
 AND user_id=$5 AND key_lineage=$6 AND task_id=$7 AND attempt_id=$8
 AND lease_version=$9 AND ticket_ref=$10 AND input_revision=$11 AND agent_role=$12`

func (b Binding) args() []any {
	return []any{b.OrganizationID, b.ProjectID, b.WorkspaceID, b.GatewayProjectID, b.UserID, b.KeyLineage, b.TaskID, b.AttemptID, b.LeaseVersion, b.TicketRef, b.InputRevision, b.Role}
}

type record struct {
	Receipt
	hash string
	size int64
}

func find(ctx context.Context, row *sql.Row) (record, error) {
	var r record
	err := row.Scan(&r.ResultRef, &r.hash, &r.size)
	if errors.Is(err, sql.ErrNoRows) {
		return record{}, denied(ctx, "unknown receipt or lease")
	}
	if err != nil {
		return record{}, ErrStorage
	}
	if !hostRef.MatchString(r.ResultRef) {
		return record{}, denied(ctx, "invalid reference")
	}
	return r, nil
}

// Stage takes decoded UTF-8 verbatim. created distinguishes HTTP 201 from 200.
// Only an active lease can create a receipt. A completed replay must match release.
func (s *Store) Stage(ctx context.Context, b Binding, output string) (receipt Receipt, created bool, err error) {
	task, err := s.authorize(ctx, b, "host_reference")
	if err != nil {
		return Receipt{}, false, err
	}
	if !utf8.ValidString(output) {
		return Receipt{}, false, denied(ctx, "invalid encoding")
	}
	hash := digest(output)
	if task.Status == "succeeded" && hostRef.MatchString(task.ResultRef) {
		return replay(ctx, s.db.QueryRowContext(ctx, lookup, b.args()...), hash, task.ResultRef)
	}
	if task.Status != "running" || task.ResultRef != "" || !time.Now().Before(task.ExpiresAt) {
		return Receipt{}, false, denied(ctx, "inactive attempt")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Receipt{}, false, ErrStorage
	}
	defer tx.Rollback()
	// Reserve the attempt before writing. Readers cannot see an incomplete object.
	const insert = `INSERT INTO public.evidence_receipts
 (organization_id,project_id,workspace_id,gateway_project_id,user_id,key_lineage,
 task_id,attempt_id,lease_version,ticket_ref,input_revision,agent_role,
 expires_at,result_ref,output_sha256,byte_count)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
 ON CONFLICT DO NOTHING RETURNING result_ref`
	var key [20]byte
	rand.Read(key[:])
	receipt.ResultRef = "collie/" + strings.ToLower(base32.StdEncoding.EncodeToString(key[:]))
	args := append(b.args(), task.ExpiresAt, receipt.ResultRef, hash, len(output))
	err = tx.QueryRowContext(ctx, insert, args...).Scan(&receipt.ResultRef)
	if errors.Is(err, sql.ErrNoRows) {
		return replay(ctx, tx.QueryRowContext(ctx, lookup, b.args()...), hash, "")
	}
	if err != nil {
		return Receipt{}, false, ErrStorage
	}
	if err = s.objects.put(ctx, receipt.ResultRef, output); err != nil {
		return Receipt{}, false, ErrStorage
	}
	if !time.Now().Before(task.ExpiresAt) {
		return Receipt{}, false, denied(ctx, "expired during storage")
	}
	if err = tx.Commit(); err != nil {
		return Receipt{}, false, ErrStorage
	}
	return receipt, true, nil
}

func replay(ctx context.Context, row *sql.Row, hash, released string) (Receipt, bool, error) {
	r, err := find(ctx, row)
	if err != nil {
		return Receipt{}, false, err
	}
	if released != "" && r.ResultRef != released {
		return Receipt{}, false, denied(ctx, "release mismatch")
	}
	if r.hash != hash {
		slog.WarnContext(ctx, "conflicting evidence callback")
		return Receipt{}, false, ErrConflict
	}
	return r.Receipt, false, nil
}

// ReadReleased never treats a receipt as a bearer capability.
func (s *Store) ReadReleased(ctx context.Context, b Binding) (string, error) {
	task, err := s.authorize(ctx, b, "host_reference")
	if err != nil {
		return "", err
	}
	if task.Status != "succeeded" || !hostRef.MatchString(task.ResultRef) {
		return "", denied(ctx, "not released")
	}
	r, err := find(ctx, s.db.QueryRowContext(ctx, lookup, b.args()...))
	if err != nil {
		return "", err
	}
	if r.ResultRef != task.ResultRef {
		return "", denied(ctx, "release mismatch")
	}
	output, err := s.objects.get(ctx, r.ResultRef, r.size)
	if err != nil {
		return "", ErrStorage
	}
	if int64(len(output)) != r.size || digest(output) != r.hash {
		return "", denied(ctx, "digest mismatch")
	}
	return output, nil
}

type Verified struct {
	ResultRef    string `json:"result_ref"`
	Output       string `json:"output"`
	OutputSHA256 string `json:"output_sha256"`
}

// ReadVerified requires a fresh /result from the same authenticated Gateway.
func (s *Store) ReadVerified(ctx context.Context, b Binding, fetch func(context.Context, Binding) (Verified, error)) (string, error) {
	task, err := s.authorize(ctx, b, "gateway_verified")
	if err != nil {
		return "", err
	}
	if fetch == nil || task.Status != "succeeded" || !ref.MatchString(task.ResultRef) {
		return "", denied(ctx, "not verified")
	}
	v, err := fetch(ctx, b)
	if err != nil {
		return "", err
	}
	if v.ResultRef != task.ResultRef || len(v.Output) > 32768 || !utf8.ValidString(v.Output) || strings.ContainsRune(v.Output, 0) || digest(v.Output) != v.OutputSHA256 {
		return "", denied(ctx, "invalid verified result")
	}
	return v.Output, nil
}
