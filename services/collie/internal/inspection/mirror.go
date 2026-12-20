package inspection

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

type mirror struct{ Repository, Mode, Locator, Authority, Branch, Base string }

var externalName = regexp.MustCompile("^[a-zA-Z0-9_-]+$")

func (m mirror) resolve(ctx context.Context, tx pgx.Tx, instance string) (string, error) {
	if m.Mode == "local" && m.Authority == "" {
		return m.Locator, nil
	}
	var approved []mirror
	if json.Unmarshal([]byte(os.Getenv("COLLIE_REPOSITORY_MIRRORS")), &approved) != nil {
		return "", denied
	}
	found := false
	for _, a := range approved {
		if a.Repository == m.Repository {
			if found || a != m {
				return "", denied
			}
			found = true
		}
	}
	if !found || m.Authority == "" {
		return "", denied
	}
	switch m.Mode {
	case "external":
		if instance != m.Authority || !externalName.MatchString(m.Locator) {
			return "", denied
		}
	case "remote":
		var endpoint, resource string
		err := tx.QueryRow(ctx, `select c.endpoint,g.resource_ref from connection_grants g join connections c on c.id=g.connection_id
 where g.id=$1 and g.revoked_at is null and 'read'=any(g.actions) and c.enabled and c.kind in ('git','gitlab')
 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id) for share of c,g`, m.Authority).Scan(&endpoint, &resource)
		if err != nil || !bound(m.Locator, endpoint, resource) {
			return "", denied
		}
	default:
		return "", denied
	}
	return os.Getenv("COLLIE_REPOSITORY_ROOT") + "/" + m.Repository, nil
}

// Match T18. SSH requires an explicit full resource on the same host.
func bound(locator, endpoint, resource string) bool {
	u, e := url.Parse(locator)
	if e != nil || u.Hostname() == "" || u.User != nil || !strings.HasPrefix(locator, u.Scheme+"://") || (u.Scheme != "https" && u.Scheme != "ssh") || strings.ContainsAny(locator, "?#%\\") || strings.IndexFunc(locator, unicode.IsSpace) >= 0 || !strings.HasPrefix(u.Path, "/") {
		return false
	}
	for _, part := range strings.Split(u.Path[1:], "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	base := strings.TrimSuffix(endpoint, "/")
	if resource == locator {
		return endpoint == locator || strings.EqualFold(base, u.Scheme+"://"+u.Host) || u.Scheme == "ssh" && strings.EqualFold(base, "https://"+u.Host)
	}
	if strings.ContainsAny(base+resource, "?#%\\") || !strings.HasPrefix(base, "https://") {
		return false
	}
	target, e := url.Parse(base + "/" + resource)
	return e == nil && resource != "" && u.Scheme == "https" && target.User == nil && target.RawQuery == "" && target.Fragment == "" && strings.EqualFold(target.Host, u.Host) && target.EscapedPath() == u.EscapedPath()
}
