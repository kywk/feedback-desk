package resolutionconfig

import (
	"collie-contracts/routing"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/platform"
	"collie/internal/queue"
	auto "collie/internal/resolutionauto"
	v "collie/internal/verification"
	qa "collie/internal/verificationagent"
	proof "collie/internal/verificationproof"
	"github.com/jackc/pgx/v5"
)

type assignment struct {
	Lease                                                                          lease
	Definition, Instance, Protocol, Provider, Endpoint, Target, Revision, Currency string
	Deadline                                                                       time.Time
	MaxCost, MaxTokens                                                             int64
	ProofTTL                                                                       time.Duration
	Cleanup                                                                        bool
}

func (p policy) service(ctx context.Context, tx pgx.Tx, s platform.Scope) bool {
	var ok bool
	return s.UserID.String() == p.worker && tx.QueryRow(ctx, `select true from users u join organization_members m on m.user_id=u.id and m.state='active'
 join workspace_members w on w.member_id=m.id and w.state='active'
 where u.id=$1 and u.id=scope_id('app.user_id') and u.kind='service' and u.disabled_at is null
 and m.organization_id=$2 and w.workspace_id=$3 and exists(select from member_roles where member_id=w.id and role='developer')
 for share of u,m,w`, s.UserID, s.OrganizationID, s.WorkspaceID).Scan(&ok) == nil && ok
}

func (p policy) workerFor(ctx context.Context, s platform.Scope, u v.Subject, runs []v.Run) (qa.Worker, error) {
	var w qa.Worker
	if len(runs) == 0 {
		return w, v.ErrDenied
	}
	key := v.QAKey(u, runs)
	load := func() (assignment, error) { return read[assignment](p, time.Now(), "qa", s, u, key) }
	a, err := load()
	route, ok := routing.Resolve("external", a.Protocol)
	if err != nil || !ok || route.Executor != routing.Claim || a.Definition == "" || a.Instance == "" || a.Revision == "" || a.ProofTTL <= 0 || a.ProofTTL > 24*time.Hour || a.MaxTokens <= 0 || a.MaxCost < 0 || a.Currency == "" {
		return w, v.ErrDenied
	}
	l := a.Lease
	if !l.valid() || a.Provider == "" || a.Target == "" || a.Endpoint == "" || !a.Cleanup && !time.Now().Before(a.Deadline) {
		return w, v.ErrDenied
	}
	job := queue.Job{ID: l.ID, Ticket: u.TicketID, Version: u.VersionID, Stage: "verification", Revision: u.SourceRevision, Owner: l.Owner, Token: l.Token, Epoch: l.Epoch}
	valid := func(ctx context.Context, tx pgx.Tx, sc platform.Scope) bool {
		current, err := load()
		if err != nil || current != a {
			return false
		}
		var ok bool
		if a.Cleanup {
			return sc == s && p.service(ctx, tx, s) && tx.QueryRow(ctx, `select true from work_items j join agent_tasks t on t.work_id=j.id
 where j.id=$1 and j.run_id=$2 and j.stage='verification' and j.state='cancelled'
 and t.operation_key=$3 and t.input_version_id=$4 and t.role='qa' for share of j,t`, l.ID, u.RunID, key, u.VersionID).Scan(&ok) == nil && ok
		}
		if tx.QueryRow(ctx, `select true from work_items j join agent_definitions d on d.id=$1 and d.role='qa'
 join ai_providers p on p.id=d.provider_id and p.enabled and p.kind='external' and p.endpoint_mode=$2
 join connection_grants g on g.id=p.grant_id and g.revoked_at is null and 'invoke'=any(g.actions)
 join connections c on c.id=g.connection_id and c.enabled and c.kind=$2
 join agent_instances i on i.definition_id=d.id and i.id=$3 and i.revoked_at is null and i.credential_hash is not null
 where j.id=$4 and j.stage='verification' and j.run_id=$5 and j.state='leased' and j.lease_owner=$6
 and j.lease_token=$7 and j.writer_epoch=$8 and j.lease_until>clock_timestamp()
 and p.id=$9 and c.endpoint=$10 and d.target=$11 and g.resource_ref=d.target
 and (c.private_workspace_id is null or c.private_workspace_id=j.workspace_id)
 for share of j,p,g,c,i`, a.Definition, a.Protocol, a.Instance, l.ID, u.RunID, l.Owner, l.Token, l.Epoch, a.Provider, a.Endpoint, a.Target).Scan(&ok) != nil || !ok {
			return false
		}
		if sc != s {
			return p.allowRecovery(ctx, tx, sc, s, u, key, a)
		}
		o, err := p.authorize(ctx, tx, s, u, auto.Request{Action: "validate"}, &l)
		return err == nil && reflect.DeepEqual(o.Runs, runs)
	}
	err = platform.WithScope(ctx, p.db, s, func(tx pgx.Tx) error {
		if !valid(ctx, tx, s) {
			return v.ErrDenied
		}
		if a.Cleanup {
			return nil
		}
		return tx.QueryRow(ctx, "select lease_until,attempts from work_items where id=$1", job.ID).Scan(&job.Until, &job.Attempts)
	})
	if err != nil {
		return w, err
	}
	authenticate := func(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
		if ref == "" || t.Key != key || t.Work != job.ID || !valid(ctx, tx, s) {
			return authority.Receipt{}, agent.ErrDenied
		}
		return read[authority.Receipt](p, time.Now(), "receipt", s, u, key, t.Task, t.Attempt, t.Currency, ref)
	}
	auth, err := authority.New(func(ctx context.Context, tx pgx.Tx, sc platform.Scope, t agent.Task, e agent.Event) (authority.Decision, error) {
		var deny authority.Decision
		if (sc != s && e.Action != "recover") || t.Work != job.ID || t.Key != key || t.Version != u.VersionID || t.Phase != "verification" || t.Route.Definition != a.Definition || t.Route.Instance != a.Instance || t.Route.Source != "external" || t.Route.Protocol != a.Protocol || t.Route.Provider != a.Provider || t.Route.Target != a.Target || !valid(ctx, tx, sc) {
			return deny, agent.ErrDenied
		}
		switch e.Action {
		case "recover", "cancel", "cancelled":
			// valid has already checked the service for cleanup or a separate recovery scope.
			if !a.Cleanup && (e.Action != "recover" || sc == s || t.WorkLease != l.Token || t.WriterEpoch != l.Epoch) {
				return deny, agent.ErrDenied
			}
			return authority.Decision{Caller: true, Recovery: true}, nil
		case "dispatch":
			if a.Cleanup || t.Currency != a.Currency || t.MaxCost != a.MaxCost || t.MaxTokens != a.MaxTokens || !t.Deadline.Equal(a.Deadline.UTC().Truncate(time.Microsecond)) || t.WorkLease != l.Token || t.WriterEpoch != l.Epoch || len(t.Route.Tools)+len(t.Route.Commands)+len(t.Route.Knowledge) != 0 || !slices.Equal(t.Required, []string{"text"}) {
				return deny, agent.ErrDenied
			}
			refs := []string{runs[0].DeploymentDigest}
			for _, r := range runs {
				refs = append(refs, r.RunRef)
			}
			return authority.Decision{Caller: true, Source: true, Credential: true, Egress: true, Revision: a.Revision, References: refs}, nil
		}
		return deny, agent.ErrDenied
	}, authenticate)
	if err != nil {
		return w, err
	}
	store := proof.Store{DB: p.db, ProofTTL: a.ProofTTL, Check: func(ctx context.Context, tx pgx.Tx, sc platform.Scope, q v.Subject, x proof.Access) ([]string, error) {
		if sc != s || q != u || a.Cleanup || !reflect.DeepEqual(x.Runs, runs) || !valid(ctx, tx, s) {
			return nil, v.ErrDenied
		}
		if x.Task.Task != "" || x.ProofID != "" {
			t := x.Task
			if x.ProofID == "" || t.State != "completed" || t.Route.Instance != a.Instance || t.Route.Provider != a.Provider || t.WorkLease != l.Token || t.WriterEpoch != l.Epoch {
				return nil, v.ErrDenied
			}
			if err := verifyCompleted(ctx, tx, auth, t); err != nil {
				return nil, err
			}
		}
		var text string
		if tx.QueryRow(ctx, "select acceptance from repair_plans where id=$1 and digest=$2", u.PlanID, u.PlanDigest).Scan(&text) != nil {
			return nil, v.ErrDenied
		}
		var criteria []string
		if json.Unmarshal([]byte(text), &criteria) != nil {
			criteria = []string{text}
		}
		return criteria, nil
	}}
	return qa.Worker{Job: job, Proofs: store, Authority: auth, Route: agent.Route{Source: "external", Definition: a.Definition, Instance: a.Instance, Protocol: a.Protocol}, Deadline: a.Deadline, Currency: a.Currency, MaxTokens: a.MaxTokens, MaxCost: a.MaxCost}, nil
}

// PostgreSQL jsonb inserts spaces into RawMessage. Use the signed envelope's
// JSON encoding before R6 compares bytes. Preserve field and array order.
func verifyCompleted(ctx context.Context, tx pgx.Tx, auth *authority.Authority, t agent.Task) error {
	if len(t.Result) == 0 {
		return agent.ErrDenied
	}
	result, err := json.Marshal(t.Result)
	if err != nil {
		return agent.ErrDenied
	}
	return auth.Verify(ctx, tx, t, agent.Event{Action: "completed", Attempt: t.Attempt, Instance: t.Route.Instance, Lease: t.Lease, External: t.External, Context: t.Context, Proof: t.Proof, Tokens: t.Tokens, Cost: t.Cost, Result: result})
}

func (p policy) allowRecovery(ctx context.Context, tx pgx.Tx, service, engineer platform.Scope, u v.Subject, key string, a assignment) bool {
	if service.UserID == engineer.UserID || service.OrganizationID != engineer.OrganizationID || service.WorkspaceID != engineer.WorkspaceID || !p.service(ctx, tx, service) {
		return false
	}
	pin, err := read[string](p, time.Now(), "recover", service, engineer, u, key, a)
	return err == nil && pin != "" && pin == sourcePin(ctx, tx, service, u.TicketID)
}
