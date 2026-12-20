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

func (Reader) Kind() string { return "airedale" }

func (a Reader) request(ctx context.Context, r source.Reference, path string, msg *source.Comment) (*http.Response, error) {
	u, e := url.Parse(a.Origin)
	if r.Kind != "airedale" || e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || a.Origin != "https://"+u.Host || strings.TrimSuffix(r.Endpoint, "/") != a.Origin || a.TokenDir == "" || r.Actor == "" || !valid(r.Project) || (r.ExternalID != "" && !valid(r.ExternalID)) || !valid(r.Connection) {
		return nil, source.Hidden
	}
	token, e := os.ReadFile(filepath.Join(a.TokenDir, r.Connection, fmt.Sprintf("%x", sha256.Sum256([]byte(r.Actor)))))
	if e != nil || strings.TrimSpace(string(token)) == "" {
		return nil, source.Hidden
	}
	method := "GET"
	var body io.Reader
	if msg != nil {
		method = "POST"
		data, _ := json.Marshal(map[string]string{"visibility": "public", "body": msg.Body})
		body = strings.NewReader(string(data))
	}
	req, e := http.NewRequestWithContext(ctx, method, a.Origin+"/api/v1/workspaces/"+r.Project+path, body)
	if e != nil {
		return nil, e
	}
	if msg != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", msg.Operation)
		req.Header.Set("If-Match", msg.ETag)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	c := http.Client{Transport: a.transport, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c.Do(req)
}
func (a Reader) Read(ctx context.Context, r source.Reference) (source.Snapshot, error) {
	var s source.Snapshot
	if !valid(r.ExternalID) {
		return s, source.Hidden
	}
	res, e := a.request(ctx, r, "/tickets/"+r.ExternalID, nil)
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
	s.ETag = res.Header.Get("ETag")
	if len(res.Header.Values("ETag")) != 1 || !source.StrongETag(s.ETag) || strings.TrimSpace(s.Version) == "" {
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

func (a Reader) Changes(ctx context.Context, r source.Reference, cursor string) (source.Page, error) {
	var p source.Page
	path := "/changes"
	if cursor != "" {
		path += "?cursor=" + url.QueryEscape(cursor)
	}
	res, e := a.request(ctx, r, path, nil)
	if e != nil {
		return p, e
	}
	defer res.Body.Close()
	data, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if e != nil || res.StatusCode != 200 || json.Unmarshal(data, &p) != nil || p.Changes == nil || p.NextCursor == "" {
		return source.Page{}, source.Unknown
	}
	return p, nil
}

func (a Reader) Post(ctx context.Context, c source.Comment) (string, error) {
	if !valid(c.Operation) || !valid(c.ExternalID) || c.Version == "" || !source.StrongETag(c.ETag) || strings.TrimSpace(c.Body) == "" {
		return "", source.Hidden
	}
	res, e := a.request(ctx, c.Reference, "/tickets/"+c.ExternalID+"/messages", &c)
	if e != nil {
		return "", source.Unknown
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 400, 401, 403, 404, 409, 412, 422, 428:
		return "", source.Hidden
	}
	var receipt struct{ OperationID, ResourceID, State string }
	data, e := io.ReadAll(io.LimitReader(res.Body, 65536))
	if e != nil || res.StatusCode != 202 || json.Unmarshal(data, &receipt) != nil || !valid(receipt.OperationID) || !valid(receipt.ResourceID) || (receipt.State != "recorded" && receipt.State != "accepted") {
		return "", source.Unknown
	}
	return receipt.OperationID, nil
}

// The Airedale contract returns the original receipt for an identical
// operation key, body and strong precondition. There is no lookup URL.
func (a Reader) Lookup(ctx context.Context, c source.Comment) (string, error) {
	return a.Post(ctx, c)
}
