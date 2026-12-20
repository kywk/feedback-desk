package main

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"collie/internal/cases"
	delivery "collie/internal/invitation"
	"collie/internal/platform"
	"collie/internal/resolution"
	"collie/internal/source"
	v "collie/internal/verification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type origin struct {
	Recipient                                      bool
	Ref                                            source.Reference
	Binding, Instance, Revision, Reporter, Version string
	Epoch, Row                                     int64
}

func refresh(ctx context.Context, c resolution.Config, s platform.Scope, observed map[string]origin) error {
	for _, o := range observed {
		if o.Ref.Kind == "builtin" {
			continue
		}
		if c.Reader == nil || o.Ref.Actor == "" {
			return v.ErrDenied
		}
		reader := c.Reader(s)
		if reader == nil {
			return v.ErrDenied
		}
		snap, err := reader.Read(ctx, o.Ref)
		if err != nil || snap.TicketID != o.Ref.ExternalID || snap.Version != o.Revision || snap.ReporterRef != o.Reporter || o.Recipient && (!snap.Writable() || snap.Status == "resolved") {
			return v.ErrDenied
		}
	}
	return nil
}

type approval struct{ ref, digest, visibility, deliveryJSON string }

func (q request) check(ctx context.Context, tx pgx.Tx, s platform.Scope, c checks, observed map[string]origin, final bool) (approval, error) {
	var empty approval
	var conditions []string
	store := cases.Store{}
	store.Access = func(ctx context.Context, tx pgx.Tx, s platform.Scope, i cases.Input) cases.Access {
		o := origin{Recipient: i.TicketID == q.TicketID, Revision: i.SourceRevision, Reporter: i.Reporter, Version: i.VersionID}
		var external string
		if tx.QueryRow(ctx, `select t.binding_id::text,t.instance_key,t.external_id,b.row_version from tickets t join source_bindings b on b.id=t.binding_id where t.id=$1 for share of b`, i.TicketID).Scan(&o.Binding, &o.Instance, &external, &o.Row) != nil {
			return cases.Access{}
		}
		actor := source.Scope{Org: s.OrganizationID.String(), Workspace: s.WorkspaceID.String(), User: s.UserID.String()}
		action := "read"
		if q.Kind == invitation && i.TicketID == q.TicketID {
			action = "comment"
		}
		b, err := actor.Access(ctx, tx, o.Binding, external, action)
		if err != nil || !b.Staff || b.Instance != o.Instance || b.Kind != i.Kind || o.Revision == "" {
			return cases.Access{}
		}
		o.Ref, o.Epoch = b.Reference, b.Epoch
		if final && observed[i.TicketID] != o {
			return cases.Access{}
		}
		observed[i.TicketID] = o
		return cases.Access{Read: true, Operate: true, Revision: pin(o)}
	}
	store.Observe = func(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject) ([]v.Deployment, bool) {
		a, err := c.authorize(ctx, tx, s, u, nil)
		conditions = a.Conditions
		return nil, err == nil
	}
	if err := store.CheckShare(ctx, tx, s, q.Subject); err != nil {
		return empty, err
	}
	var phase string
	var now time.Time
	if err := tx.QueryRow(ctx, `select t.phase,clock_timestamp() from tickets t join environments e on e.id=$2
 where t.id=$1 and t.closed_at is null and ( $3 or (e.whippet_grant_id is null and e.project_ref is null and e.test_plan_ref is null))`, q.TicketID, q.EnvironmentID, q.Kind == coverage).Scan(&phase, &now); err != nil {
		return empty, err
	}
	if phase != "deployment" && phase != "verification" {
		return empty, v.ErrBlocked
	}
	if !final {
		return empty, nil
	}
	if q.Kind != invitation && (!unique(q.Coverage) || !slices.Equal(q.Coverage, conditions)) {
		return empty, v.ErrInvalid
	}
	if q.Kind == coverage {
		return approval{ref: q.PlanID, digest: pin(q.Subject), visibility: "internal"}, nil
	}
	ds := c.current(ctx, tx, q.Subject)
	if len(ds) == 0 {
		return empty, v.ErrBlocked
	}
	engine := v.Engine{Sharing: store, Authorize: c.authorize, Validate: c.validate}
	if q.Kind == manual {
		state, b, err := engine.Status(ctx, tx, s, q.Subject, ds)
		at, e := time.Parse(time.RFC3339Nano, q.ExecutedAt)
		if err != nil || state != "deployed" || b.DeploymentDigest != q.DeploymentDigest || e != nil || !strings.HasSuffix(q.ExecutedAt, "Z") || at.Location() != time.UTC || at.Before(ds[len(ds)-1].DeployedAt) || at.After(now) || !slices.Contains([]string{"passed", "failed", "inconclusive"}, q.Result) {
			return empty, v.ErrBlocked
		}
		actor := s.UserID.String()
		return approval{ref: actor, digest: pin(q.Subject, ds, actor, at, q.Result, q.Coverage), visibility: "internal"}, nil
	}
	b, err := engine.Check(ctx, tx, s, q.Subject, ds)
	if err != nil || phase != "verification" || q.Kind != invitation || q.EvidenceDigest != b.EvidenceDigest || !q.public(ds) {
		return empty, v.ErrBlocked
	}
	raw, err := json.Marshal(delivery.Approval{Clearance: b, Public: cases.Public{Summary: q.Summary, Version: q.Version, Steps: q.Steps}})
	if err != nil {
		return empty, err
	}
	return approval{ref: b.EvidenceDigest, digest: pin(q.Subject, b.EvidenceDigest, q.Summary, q.Version, q.Steps), visibility: "public", deliveryJSON: string(raw)}, nil
}

func unique(list []string) bool {
	seen := map[string]bool{}
	for _, x := range list {
		if strings.TrimSpace(x) == "" || seen[x] {
			return false
		}
		seen[x] = true
	}
	return len(list) > 0
}

var internalRef = regexp.MustCompile("(?i)://|sha256:|[0-9a-f]{32}|[0-9a-f]{8}-[0-9a-f]{4}-|[[:cntrl:]]")

func (q request) public(ds []v.Deployment) bool {
	if !unique(q.Steps) || strings.TrimSpace(q.Summary) == "" || strings.TrimSpace(q.Version) == "" {
		return false
	}
	for _, d := range ds {
		if q.Version != d.ReleaseRef {
			return false
		}
	}
	for _, x := range append([]string{q.Summary, q.Version}, q.Steps...) {
		if internalRef.MatchString(x) {
			return false
		}
	}
	return true
}

func record(ctx context.Context, tx pgx.Tx, q request, actor string, a approval) (string, error) {
	var id string
	action := "attest." + q.Kind
	digest := pin(q)
	err := tx.QueryRow(ctx, `select e.id::text from operation_receipts r join evidence e on e.id::text=r.external_ref
 where r.actor_ref=$1 and r.operation_key=$2 and r.action=$3 and r.request_digest=$4 and r.state='recorded'
 and e.ticket_id=$5 and e.revision=$6 and e.digest=$7 and e.kind=$8 and e.visibility=$9 and e.source_ref=$10
 and e.expires_at>clock_timestamp()`, actor, q.OperationKey, action, digest, q.TicketID, q.VersionID, a.digest, q.Kind, a.visibility, a.ref).Scan(&id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	// The workspace lock serializes issuance. The worker requires exactly one
	// live approval per engineer and subject, regardless of operation key.
	deliveryPin := pin(q.OrganizationID, q.WorkspaceID, actor, q.Subject)
	if q.Kind == invitation {
		var count, matched int
		e := tx.QueryRow(ctx, `select count(*),count(*) filter(where source_ref=$4 and expires_at=(select expires_at from evidence where id::text=$5))
 from evidence where ticket_id=$1 and revision=$2 and kind='case.delivery' and visibility='internal'
 and digest=$3 and expires_at>clock_timestamp()`, q.TicketID, q.VersionID, deliveryPin, a.deliveryJSON, id).Scan(&count, &matched)
		if e != nil {
			return "", e
		}
		if err == nil && (count != 1 || matched != 1) || err != nil && count != 0 {
			return "", v.ErrBlocked
		}
	}
	if err == nil {
		return id, nil
	}

	id = uuid.Must(uuid.NewV7()).String()
	_, err = tx.Exec(ctx, `insert into evidence(id,organization_id,workspace_id,ticket_id,kind,source_ref,revision,digest,visibility,expires_at)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,clock_timestamp()+interval '1 hour')`, id, q.OrganizationID, q.WorkspaceID, q.TicketID, q.Kind, a.ref, q.VersionID, a.digest, a.visibility)
	if err != nil {
		return "", err
	}
	if q.Kind == invitation {
		_, err = tx.Exec(ctx, `insert into evidence(id,organization_id,workspace_id,ticket_id,kind,source_ref,revision,digest,visibility,expires_at)
 select $1,organization_id,workspace_id,ticket_id,'case.delivery',$2,revision,$3,'internal',expires_at from evidence where id=$4`, uuid.Must(uuid.NewV7()), a.deliveryJSON, deliveryPin, id)
		if err != nil {
			return "", err
		}
	}
	_, err = tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,external_ref,checked_at)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,'recorded',$10,clock_timestamp())`, uuid.Must(uuid.NewV7()), q.OrganizationID, q.WorkspaceID, actor, q.OperationKey, action, q.TicketID, digest, q.VersionID, id)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,after_digest,outcome)
 values($1,$2,$3,$4,$5,$6,$7,$8,'recorded')`, uuid.Must(uuid.NewV7()), q.OrganizationID, q.WorkspaceID, actor, action, q.TicketID, id, a.digest)
	return id, err
}
