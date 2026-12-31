package flow

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Check the source and workspace switches independently of the publication.
// A missing policy is not an enable grant: the dispatch query also requires
// an enabled route, including for a policy installed after intake.
func AIEnabled(ctx context.Context, tx pgx.Tx, org, ws, ref string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT w.auto_triage AND b.enabled AND (b.kind='native' OR b.config @> '{"autoTriage":true}')
 AND NOT EXISTS(SELECT FROM analysis_policies p WHERE p.workspace_id=w.id AND NOT p.policy @> '{"enabled":true}')
 FROM workspaces w JOIN source_refs s ON s.workspace_id=w.id JOIN source_bindings b ON b.id=s.binding_id
 WHERE w.organization_id=$1 AND w.id=$2 AND s.id=$3 FOR SHARE OF w,b`, org, ws, ref).Scan(&ok)
	return ok, err
}

// Eligible locks each pinned resource through the caller's transaction.
// The version registry is workspace scoped and a rule cannot stand in for a skill.
func Eligible(ctx context.Context, tx pgx.Tx, org, ws string, n Node) (bool, error) {
	if !n.Human() && (n.Kind != "stage" || n.Processor.Type != "ai" || len(n.Processor.Roles) == 0) {
		return false, nil
	}
	for _, set := range []struct {
		kind string
		ids  []string
	}{{"skill", n.Processor.SkillVersionIDs}, {"rule", n.RuleVersionIDs}} {
		if len(set.ids) == 0 {
			continue
		}
		var count int
		err := tx.QueryRow(ctx, `SELECT count(*) FROM (
 SELECT id FROM workflow_resource_versions
 WHERE organization_id=$1 AND workspace_id=$2 AND kind=$3 AND state='active' AND id=ANY($4::uuid[])
 ORDER BY id FOR SHARE) resources`, org, ws, set.kind, set.ids).Scan(&count)
		if err != nil || count != len(set.ids) {
			return false, err
		}
	}
	return true, nil
}
