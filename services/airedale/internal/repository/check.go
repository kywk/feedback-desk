package repository

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Scope comes from the caller's live ticket, lease and selected RD route in
// this transaction. Never populate these grants from model tool arguments.
type Scope struct {
	OrganizationID, WorkspaceID, BindingID, InstanceID string
	RepositoryIDs, Tools, Modules                      []string
	Text                                               string
	PolicyRevision                                     int64
}

type Base struct{ Branch, Revision string }

// Pin is retained with the task. Revision is a trusted full Git object ID,
// never a branch name. Check cannot fetch the current revision itself.
type Pin struct {
	OrganizationID, WorkspaceID, BindingID, RepositoryID string
	Base                                                 Base
	PolicyRevision, BindingVersion                       int64
	RuleVersion                                          int64
	Source                                               Version
}

var revision = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Check locks one repository and its live authorities. At selection pass a
// nil expected pin. At dispatch, tool use and result acceptance pass the
// saved pin and a fresh runner observation. Any error invalidates the batch.
// Success returns a risk floor, never a lease or permission to execute.
func Check(ctx context.Context, tx pgx.Tx, s Scope, id, action, file string, observed Base, expected *Pin) (Pin, int, error) {
	if !slices.Contains(s.RepositoryIDs, id) || !slices.Contains(s.Tools, "read") || !slices.Contains(s.Tools, action) ||
		!revision.MatchString(observed.Revision) || strings.Trim(observed.Revision, "0") == "" || !relative(file) || strings.ContainsAny(file, "*?[") {
		return Pin{}, 0, ErrDenied
	}
	for _, part := range strings.Split(file, "/") {
		if strings.EqualFold(part, ".git") {
			return Pin{}, 0, ErrDenied
		}
	}
	var config map[string]any
	var maxRisk int
	var mode string
	p := Pin{OrganizationID: s.OrganizationID, WorkspaceID: s.WorkspaceID, BindingID: s.BindingID, PolicyRevision: s.PolicyRevision, RepositoryID: id, Base: observed}
	err := tx.QueryRow(ctx, `SELECT r.config,r.row_version,(a.policy->>'maxRisk')::int,a.policy->>'mode',b.row_version
 FROM repositories r JOIN analysis_policies a USING(organization_id,workspace_id)
 JOIN source_bindings b USING(organization_id,workspace_id)
 WHERE r.organization_id=$1 AND r.workspace_id=$2 AND r.id=$3 AND b.id=$4 AND b.enabled
 AND a.revision=$5 AND (a.policy->>'enabled')::boolean FOR SHARE OF r,a,b`,
		s.OrganizationID, s.WorkspaceID, id, s.BindingID, s.PolicyRevision).Scan(&config, &p.RuleVersion, &maxRisk, &mode, &p.BindingVersion)
	if err != nil {
		return Pin{}, 0, err
	}
	c, ok := Decode(config)
	if !ok || c.BaseBranch != observed.Branch || c.Mode == "external" && s.InstanceID != c.InstanceID {
		return Pin{}, 0, ErrDenied
	}
	floor, ok := s.permission(c, action, file, maxRisk)
	if !ok {
		return Pin{}, 0, ErrDenied
	}
	// Controlled repair still requires a separately verified plan approval.
	if action != "read" && action != "search" {
		floor = max(1, floor)
		if (mode != "controlled_repair" && mode != "autonomous_repair") || floor > maxRisk || floor >= 4 {
			return Pin{}, 0, ErrDenied
		}
	}
	p.Source, err = LockSource(ctx, tx, s.OrganizationID, s.WorkspaceID, c, file)
	if err != nil {
		return Pin{}, 0, err
	}
	if expected != nil && p != *expected {
		return Pin{}, 0, ErrDenied
	}
	return p, floor, nil
}

func (s Scope) permission(c Config, action, file string, maxRisk int) (int, bool) {
	read, allowed := false, false
	floor := 0
	for _, r := range c.Rules {
		if r.Action != "read" && r.Action != action || !s.matches(r) || !covers(r.Pattern, file) {
			continue
		}
		if r.Effect != "allow" || r.Risk > maxRisk {
			return 0, false
		}
		floor = max(floor, r.Risk)
		read = read || r.Action == "read"
		allowed = allowed || r.Action == action
	}
	return floor, read && allowed
}

func (s Scope) matches(r Rule) bool {
	return (len(r.Sources) == 0 || slices.Contains(r.Sources, s.BindingID)) &&
		(len(r.Modules) == 0 || slices.ContainsFunc(r.Modules, func(m string) bool { return slices.Contains(s.Modules, m) })) &&
		(len(r.Keywords) == 0 || slices.ContainsFunc(r.Keywords, func(k string) bool { return strings.Contains(strings.ToLower(s.Text), strings.ToLower(k)) }))
}

// Only * within a component and ** across components are wildcards.
func covers(pattern, file string) bool {
	parts := strings.Split(file, "/")
	reachable := make([]bool, len(parts)+1)
	reachable[0] = true
	for _, segment := range strings.Split(pattern, "/") {
		if segment == "**" {
			for i := range parts {
				reachable[i+1] = reachable[i+1] || reachable[i]
			}
			continue
		}
		segment = strings.NewReplacer("?", `\?`, "[", `\[`).Replace(segment)
		for i := len(parts) - 1; i >= 0; i-- {
			match, _ := path.Match(segment, parts[i])
			reachable[i+1] = reachable[i] && match
		}
		reachable[0] = false
	}
	return reachable[len(parts)]
}
