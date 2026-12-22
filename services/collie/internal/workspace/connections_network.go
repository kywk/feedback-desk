package workspace

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"syscall"
)

// Check each concrete dial address after DNS resolution, including retries.
// No environment proxy, redirects or pooled connections across probes.
func probeTransport(ai bool) *http.Transport {
	t := &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10}
	if !ai {
		return t
	}
	networks := strings.TrimSpace(os.Getenv("COLLIE_AI_PROBE_CIDRS"))
	if networks == "" {
		t.DialContext = func(context.Context, string, string) (net.Conn, error) { return nil, problem("endpoint_denied") }
		return t
	}
	d := net.Dialer{ControlContext: func(_ context.Context, _, address string, _ syscall.RawConn) error {
		if !allowedProbeAddress(address, networks) {
			return problem("endpoint_denied")
		}
		return nil
	}}
	t.DialContext = d.DialContext
	return t
}

func allowedProbeAddress(address, networks string) bool {
	dst, err := netip.ParseAddrPort(address)
	if err != nil {
		return false
	}
	ip := dst.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.Zone() != "" {
		return false
	}
	for raw := range strings.SplitSeq(networks, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err == nil && prefix.Contains(ip) {
			return true
		}
	}
	return false
}
