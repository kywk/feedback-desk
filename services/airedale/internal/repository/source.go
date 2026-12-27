package repository

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"airedale/internal/connection"
	"airedale/internal/provider"
	"github.com/jackc/pgx/v5"
)

var ErrDenied = errors.New("repository access denied")

func bound(c Config, g connection.Grant) bool {
	if (g.Kind != "git" && g.Kind != "gitlab") || (g.Mode != "api" && g.Mode != "hybrid") || !slices.Contains(g.Actions, "read") {
		return false
	}
	for _, r := range c.Rules {
		if r.Effect == "allow" && (r.Action == "commit" && !slices.Contains(g.Actions, "push") || r.Action == "mr" && !slices.Contains(g.Actions, "merge_request")) {
			return false
		}
	}
	base := strings.TrimSuffix(g.Endpoint, "/")
	if relative(g.ResourceRef) {
		return c.Locator == base+"/"+g.ResourceRef
	}
	if c.Locator != g.ResourceRef {
		return false
	}
	endpoint, err := url.Parse(base)
	if err != nil {
		return false
	}
	u, err := url.Parse(c.Locator)
	return err == nil && strings.EqualFold(u.Host, endpoint.Host) && (u.Path == endpoint.Path || strings.HasPrefix(u.Path, endpoint.Path+"/"))
}

// The runner must open files again under its isolated root. No filesystem
// check here can reserve a pathname until a later tool invocation.
func checkout(dir, file string) bool {
	root := os.Getenv("AIREDALE_REPOSITORY_ROOT")
	if !filepath.IsAbs(root) || root == "/" || filepath.Clean(root) != root || !strings.HasPrefix(dir, root+"/") {
		return false
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir {
		return false
	}
	for _, name := range []string{".git", ".git/HEAD", ".git/objects"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || name == ".git/HEAD" && !info.Mode().IsRegular() || name != ".git/HEAD" && !info.IsDir() {
			return false
		}
	}
	if file == "" {
		return true
	}
	if !relative(file) {
		return false
	}
	for _, part := range strings.Split(file, "/") {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return true
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

type Version struct {
	Connection, Grant, Instance int64
}

// LockSource checks a validated config without fetching a repository or
// exposing connection secrets. Keep tx open through the protected operation.
func LockSource(ctx context.Context, tx pgx.Tx, org, ws string, c Config, file string) (Version, error) {
	var v Version
	switch c.Mode {
	case "remote":
		g, err := connection.Resolve(ctx, tx, org, ws, c.GrantID)
		if err != nil {
			return v, err
		}
		if !bound(c, g) {
			return v, ErrDenied
		}
		v.Connection, v.Grant = g.Version, g.GrantVersion
	case "local":
		if !checkout(c.Locator, file) {
			return v, ErrDenied
		}
	case "external":
		var def string
		err := tx.QueryRow(ctx, `SELECT i.definition_id,i.row_version FROM agent_instances i
 JOIN analysis_policies a USING (organization_id,workspace_id)
 WHERE i.organization_id=$1 AND i.workspace_id=$2 AND i.id=$3 AND i.state='paired' AND i.credential_digest IS NOT NULL
 AND (a.policy->>'enabled')::boolean AND i.definition_id::text=(
 SELECT r->>'definitionId' FROM jsonb_array_elements(a.policy->'routes') r
 WHERE r->>'role'='rd' AND (r->>'enabled')::boolean ORDER BY (r->>'priority')::bigint,r->>'definitionId' LIMIT 1)
 FOR SHARE OF i,a`, org, ws, c.InstanceID).Scan(&def, &v.Instance)
		if err != nil {
			return v, err
		}
		p, err := provider.Resolve(ctx, tx, def)
		if err != nil {
			return v, err
		}
		if p.Role != "rd" || p.Connection.Kind != "external" || p.Target.Mode != "execution" {
			return v, ErrDenied
		}
		v.Connection = p.Connection.Version
	default:
		return v, ErrDenied
	}
	return v, nil
}
