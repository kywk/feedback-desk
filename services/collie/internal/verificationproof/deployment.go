package verificationproof

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"regexp"
	"strings"
	"time"

	"collie/internal/platform"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5"
)

// Release is the observer's atomic current snapshot at <environment UUID>.json.
// Components are actual running revisions in deployment order (ties by target
// ID), one per plan repository, using UTC microsecond precision. Refresh ObservedAt without changing DeployedAt.
// Only exact commits are supported. No inferred ancestry or fallback to history.
type Release struct {
	Kind, Source, EnvironmentID, ReleaseRef string
	EnvironmentVersion                      int64
	ObservedAt                              time.Time
	Components                              []Component
}
type Component struct {
	RepositoryID, CommitRef string
	DeployedAt              time.Time
}

var oid = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

func observe(src fs.FS, q v.Subject, env environment) (Release, error) {
	var r Release
	if src == nil {
		return r, ErrBlocked
	}
	f, err := src.Open(q.EnvironmentID + ".json")
	if err != nil {
		return r, ErrBlocked
	}
	defer f.Close()
	const limit = 1 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit || json.Unmarshal(b, &r) != nil {
		return r, ErrBlocked
	}
	// Require json.Marshal(Release) to exclude duplicate keys and extra fields.
	canonical, err := json.Marshal(r)
	if err != nil || !bytes.Equal(bytes.TrimSpace(b), canonical) || r.Kind != "deployed" || r.Source != env.source ||
		r.EnvironmentID != q.EnvironmentID || r.EnvironmentVersion != env.version || !nonempty(r.ReleaseRef) ||
		r.ObservedAt.After(env.now) || env.now.Sub(r.ObservedAt) > time.Minute {
		return r, ErrBlocked
	}
	return r, nil
}

func (s Store) Current(ctx context.Context, scope platform.Scope, q v.Subject, target v.Target) (v.Deployment, error) {
	var d v.Deployment
	a := Access{Target: target}
	err := s.scoped(ctx, scope, q, a, func(tx pgx.Tx, env environment) error {
		r, err := observe(s.Sources[env.source], q, env)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select x.repo_id::text,h.id::text,h.receipt_id::text,h.commit_ref,h.mr_ref,
 exists(select from deployments d where d.repair_id=h.id and d.environment_id=$2
 and (d.deployed_at>c."DeployedAt" or (d.deployed_at=c."DeployedAt" and d.release_ref<>$4)
 or (d.release_ref=$4 and (d.commit_ref<>h.commit_ref or d.deployed_at<>c."DeployedAt"))))
 from repair_targets x left join repair_tasks h on h.target_id=x.id and h.state='completed'
 left join jsonb_to_recordset($3::jsonb) c("RepositoryID" text,"DeployedAt" timestamptz)
 on c."RepositoryID"=x.repo_id::text
 where x.plan_id=$1 order by x.deploy_order,x.id`, q.PlanID, q.EnvironmentID, r.Components, r.ReleaseRef)
		if err != nil {
			return err
		}
		defer rows.Close()
		seen := map[string]bool{}
		var last time.Time
		i := 0
		for rows.Next() {
			var t v.Target
			var rollback bool
			if rows.Scan(&t.RepositoryID, &t.RepairID, &t.ReceiptID, &t.Commit, &t.MRRef, &rollback) != nil || rollback || i >= len(r.Components) {
				return ErrBlocked
			}
			c := r.Components[i]
			if seen[c.RepositoryID] || c.RepositoryID != t.RepositoryID || c.CommitRef != t.Commit || !oid.MatchString(t.Commit) || strings.Trim(t.Commit, "0") == "" ||
				!nonempty(t.MRRef) || c.DeployedAt.Nanosecond()%1000 != 0 || c.DeployedAt.IsZero() || c.DeployedAt.Before(last) || c.DeployedAt.After(r.ObservedAt) {
				return ErrBlocked
			}
			if t == target {
				d = v.Deployment{Target: t, CommitRef: c.CommitRef, ReleaseRef: r.ReleaseRef, DeployedAt: c.DeployedAt}
			}
			seen[c.RepositoryID] = true
			last = c.DeployedAt
			i++
		}
		if rows.Err() != nil || i != len(r.Components) || d.CommitRef == "" {
			return ErrBlocked
		}
		r.ObservedAt = time.Time{}
		ref := digest([]any{q, env.source, env.version, target.RepositoryID, d.ReleaseRef})
		d.ProofID, err = record(ctx, tx, scope, q, "deployment", ref, q.VersionID, digest([]any{q, target, r}), env.now.Add(s.ProofTTL))
		if err != nil {
			return err
		}
		a.ProofID = d.ProofID
		_, err = s.Check(ctx, tx, scope, q, a)
		return err
	})
	if err != nil {
		return v.Deployment{}, err
	}
	return d, nil
}
