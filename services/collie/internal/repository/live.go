package repository

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"collie/internal/analysis"
	"github.com/jackc/pgx/v5"
)

// live never contacts a Git host or an agent. Hold the mutable authority rows
// through the caller's transaction; check the filesystem again at tool use.
func live(ctx context.Context, tx pgx.Tx, c analysis.RepositoryInput) ([]string, error) {
	var actions []string
	var err error
	switch c.Mode {
	case "remote":
		var endpoint, resource string
		err = tx.QueryRow(ctx, `select c.endpoint,g.resource_ref,g.actions from connection_grants g join connections c on c.id=g.connection_id
 where g.id=$1 and g.revoked_at is null and 'read'=any(g.actions) and c.enabled and c.kind in ('git','gitlab')
 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id) for share of c,g`, c.GrantID).Scan(&endpoint, &resource, &actions)
		if err == nil && !bound(c.Locator, endpoint, resource) {
			return nil, invalid
		}
	case "external":
		var active bool
		err = tx.QueryRow(ctx, `select true from agent_instances i join agent_definitions d on d.id=i.definition_id
 join ai_providers p on p.id=d.provider_id join connection_grants g on g.id=p.grant_id join connections c on c.id=g.connection_id
 where i.id=$1 and i.revoked_at is null and i.credential_hash is not null and d.role='rd' and p.kind='external' and p.enabled and c.kind in ('mcp','bridge') and (p.endpoint_mode is null or p.endpoint_mode=c.kind)
 and g.revoked_at is null and 'invoke'=any(g.actions) and c.enabled and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 for share of i,p,g,c`, c.InstanceID).Scan(&active)
	case "local":
		if !local(c.Locator, "") {
			return nil, invalid
		}
	default:
		return nil, invalid
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, invalid
	}
	return actions, err
}

func bound(locator, endpoint, resource string) bool {
	u, ok := remote(locator)
	if !ok {
		return false
	}
	if resource == locator {
		// Connection management accepts HTTPS endpoints only. SSH requires
		// an explicit full SSH resource on that same host.
		base := strings.TrimSuffix(endpoint, "/")
		return endpoint == locator || strings.EqualFold(base, u.Scheme+"://"+u.Host) ||
			u.Scheme == "ssh" && strings.EqualFold(base, "https://"+u.Host)
	}
	if !relative(resource) {
		return false
	}
	base := strings.TrimSuffix(endpoint, "/")
	target, ok := remote(base + "/" + resource)
	if !ok {
		return false
	}
	return strings.EqualFold(u.Host, target.Host) && u.Scheme == target.Scheme && u.Path == target.Path
}

// Only canonical checkout directories below a trusted root. Reject redirected
// Git metadata, linked worktrees and symlink components, including dangling ones.
func local(dir, file string) bool {
	root := os.Getenv("COLLIE_REPOSITORY_ROOT")
	if !filepath.IsAbs(root) || root == "/" || filepath.Clean(root) != root || !strings.HasPrefix(dir, root+"/") {
		return false
	}
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || real != dir {
		return false
	}
	for _, name := range []string{".git", ".git/HEAD", ".git/objects"} {
		fi, e := os.Lstat(filepath.Join(dir, name))
		if e != nil || name == ".git/HEAD" && !fi.Mode().IsRegular() || name != ".git/HEAD" && !fi.IsDir() {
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
		fi, e := os.Lstat(dir)
		if errors.Is(e, os.ErrNotExist) {
			return true
		}
		if e != nil || fi.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}
