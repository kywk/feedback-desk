package connection

import (
	"encoding/json"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode"
)

type destination struct {
	OrganizationID string `json:"organizationId"`
	Kind           string `json:"kind"`
	Endpoint       string `json:"endpoint"`
	IP             string `json:"ip"`
}

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !strings.HasPrefix(raw, "https://") || u.Hostname() == "" || u.User != nil {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		if err != nil || port == 0 {
			return false
		}
	}
	return !strings.HasSuffix(u.Host, ":") && !strings.ContainsAny(raw, "?#%\\") && strings.IndexFunc(raw, unicode.IsSpace) < 0 &&
		(u.Path == "" || u.Path == "/" || strings.TrimSuffix(u.Path, "/") == path.Clean(u.Path))
}

// Match the entire configured URL. No URL from a grant, response or redirect
// participates in selecting the dial address.
func approvedIP(org, kind, endpoint string) string {
	var list []destination
	if org == "" || kind == "" || !validURL(endpoint) || json.Unmarshal([]byte(os.Getenv("AIREDALE_CONNECTION_ENDPOINTS")), &list) != nil {
		return ""
	}
	var ip string
	for _, d := range list {
		if d.OrganizationID != org || d.Kind != kind || d.Endpoint != endpoint {
			continue
		}
		addr, err := netip.ParseAddr(d.IP)
		if err != nil || addr.Zone() != "" || ip != "" {
			return ""
		}
		addr = addr.Unmap()
		if !addr.IsGlobalUnicast() && !addr.IsLoopback() {
			return ""
		}
		ip = addr.String()
	}
	return ip
}

func Approved(org, kind, endpoint string) bool { return approvedIP(org, kind, endpoint) != "" }
