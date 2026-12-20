package airedale

import (
	"collie/internal/source"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Tokens are delegated per verified external account and connection.
// Only a deployment-pinned origin can receive them. Never forward Collie Bearer.
type Reader struct {
	Origin, TokenDir string
	transport        http.RoundTripper
}

func (a Reader) Read(ctx context.Context, r source.Reference) (source.Snapshot, error) {
	var s source.Snapshot
	u, e := url.Parse(a.Origin)
	if r.Kind != "airedale" || e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || a.Origin != "https://"+u.Host || strings.TrimSuffix(r.Endpoint, "/") != a.Origin || a.TokenDir == "" || r.Actor == "" || !valid(r.Project) || !valid(r.ExternalID) || !valid(r.Connection) {
		return s, source.Hidden
	}
	token, e := os.ReadFile(filepath.Join(a.TokenDir, r.Connection, fmt.Sprintf("%x", sha256.Sum256([]byte(r.Actor)))))
	if e != nil || strings.TrimSpace(string(token)) == "" {
		return s, source.Hidden
	}
	req, e := http.NewRequestWithContext(ctx, "GET", a.Origin+"/api/v1/workspaces/"+r.Project+"/tickets/"+r.ExternalID, nil)
	if e != nil {
		return s, e
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	c := http.Client{Transport: a.transport, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := c.Do(req)
	if e != nil {
		return s, e
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403, 404:
		return s, source.Hidden
	case 200:
	default:
		return s, errors.New("read failed")
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if e != nil {
		return s, e
	}
	if json.Unmarshal(b, &s) != nil || s.TicketID != r.ExternalID {
		return s, source.Hidden
	}
	if s.Status == "" {
		s.Status = s.SourceState
	}
	if s.Status == "reopened" {
		s.Status = "open"
	}
	return s, nil
}
func valid(s string) bool { return len(s) == 36 && uuid.Validate(s) == nil }
