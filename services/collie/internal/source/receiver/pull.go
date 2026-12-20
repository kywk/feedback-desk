package receiver

import (
	"bytes"
	"collie/internal/intake"
	"collie/internal/source/native"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type delivery struct {
	DeliveryID string      `json:"deliveryId"`
	EventID    string      `json:"eventId"`
	Provider   string      `json:"provider"`
	Token      string      `json:"leaseToken"`
	Until      time.Time   `json:"leaseUntil"`
	Payload    native.Hint `json:"payload"`
}

// encoding/json also accepts case-insensitive aliases. Compare exact keys.
func fields(raw []byte, keys ...string) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || len(m) != len(keys) {
		return false
	}
	for _, k := range keys {
		if m[k] == nil {
			return false
		}
	}
	return true
}
func batch(raw []byte, kind string) ([]delivery, error) {
	var b struct{ Items []json.RawMessage }
	if !unique(raw) || !fields(raw, "items") || json.Unmarshal(raw, &b) != nil || b.Items == nil {
		return nil, intake.ErrInvalid
	}
	items := make([]delivery, len(b.Items))
	for i, v := range b.Items {
		d := &items[i]
		var obj map[string]json.RawMessage
		if !fields(v, "deliveryId", "eventId", "provider", "leaseToken", "leaseUntil", "payload") || json.Unmarshal(v, d) != nil || json.Unmarshal(v, &obj) != nil || !valid(d.EventID, d.Payload) || d.Provider != kind || !isUUID(d.DeliveryID) || strings.TrimSpace(d.Token) == "" || d.Until.IsZero() {
			return nil, intake.ErrInvalid
		}
		keys := []string{"externalId", "kind", "changeRef", "occurredAt"}
		if d.Payload.Kind == "comment" {
			keys = append(keys, "commentId")
		}
		if !fields(obj["payload"], keys...) {
			return nil, intake.ErrInvalid
		}
	}
	return items, nil
}
func isUUID(v string) bool { return len(v) == 36 && uuid.Validate(v) == nil }

var unavailable = errors.New("receiver unavailable")

func request(ctx context.Context, c *http.Client, path, key string, body []byte) ([]byte, error) {
	method, want := "GET", 200
	if key != "" {
		method, want = "POST", 202
	}
	for attempt := 0; attempt < 3; attempt++ {
		req, e := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
		if e != nil {
			return nil, intake.ErrInvalid
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("Content-Type", "application/json")
		}
		delay := time.Second << attempt
		resp, e := c.Do(req)
		if e == nil {
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
			resp.Body.Close()
			if len(data) > limit {
				return nil, intake.ErrInvalid
			}
			if readErr == nil && resp.StatusCode == want {
				return data, nil
			}
			if resp.StatusCode == 409 {
				return nil, intake.Conflict
			}
			if resp.StatusCode != 429 && resp.StatusCode < 500 && readErr == nil {
				return nil, intake.ErrDenied
			}
			if n, e := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 32); e == nil && n > 0 {
				delay = time.Duration(n) * time.Second
			}
		}
		if attempt == 2 {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	return nil, unavailable
}

// Pull requires a trusted HTTPS origin and a client whose transport injects
// the service Bearer for this binding. Never follow even same-origin redirects.
func Pull(ctx context.Context, s intake.Sync, a native.Adapter, client *http.Client, baseURL string) error {
	u, e := url.Parse(baseURL)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" || !isUUID(s.Binding) || client == nil || a == nil || a.Kind() != "jira" && a.Kind() != "gitlab" {
		return intake.ErrInvalid
	}
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if c.Timeout == 0 {
		c.Timeout = 15 * time.Second
	}
	path := strings.TrimSuffix(u.String(), "/") + "/api/v1/connections/" + s.Binding + "/deliveries"
	raw, e := request(ctx, &c, path, "", nil)
	if e != nil {
		return e
	}
	items, e := batch(raw, a.Kind())
	if e != nil {
		return e
	}
	var failures []error
	for _, d := range items {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !d.Until.After(time.Now()) {
			failures = append(failures, intake.Conflict)
			continue
		}
		res, err := Accept(ctx, s, a, d.EventID, d.Payload)
		if err != nil || !isUUID(res.Receipt) {
			failures = append(failures, unavailable)
			continue
		}
		body, _ := json.Marshal(map[string]string{"receiptId": res.Receipt, "leaseToken": d.Token})
		key := fmt.Sprintf("%x", sha256.Sum256([]byte(s.Binding+d.DeliveryID+d.Token)))
		reply, err := request(ctx, &c, path+"/"+d.DeliveryID+"/ack", key, body)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		var ack map[string]string
		if !unique(reply) || json.Unmarshal(reply, &ack) != nil || len(ack) != 3 || !isUUID(ack["operationId"]) || ack["resourceId"] != d.DeliveryID || ack["state"] != "accepted" && ack["state"] != "recorded" && ack["state"] != "reconciling" {
			failures = append(failures, intake.ErrInvalid)
		}
	}
	return errors.Join(failures...)
}

// ServiceTransport confines one service credential to its configured origin and binding.
type ServiceTransport struct {
	Origin, Binding, Token string
	Base                   http.RoundTripper
}

func (t ServiceTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	path := "/api/v1/connections/" + t.Binding + "/deliveries"
	tail, ok := strings.CutPrefix(r.URL.Path, path+"/")
	if t.Base == nil || !isUUID(t.Binding) || t.Token == "" || r.URL.Scheme != "https" || "https://"+r.URL.Host != t.Origin || r.Host != r.URL.Host || r.URL.User != nil || r.URL.RawQuery != "" || r.URL.RawPath != "" ||
		!(r.Method == "GET" && r.URL.Path == path || r.Method == "POST" && ok && strings.HasSuffix(tail, "/ack") && isUUID(strings.TrimSuffix(tail, "/ack"))) {
		return nil, intake.ErrDenied
	}
	out := r.Clone(r.Context())
	out.Header.Set("Authorization", "Bearer "+t.Token)
	return t.Base.RoundTrip(out)
}
