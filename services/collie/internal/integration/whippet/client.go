// Package whippet connects Collie's verification port to a scoped HTTPS endpoint.
package whippet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"collie/internal/platform"
	"collie/internal/verification"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrDenied      = errors.New("whippet access denied")
	ErrUnconfirmed = errors.New("whippet result unconfirmed")
	id             = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.:-]{0,255}$`)
	digest         = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

type Action string

const (
	Start         Action = "start"
	Lookup        Action = "lookup"
	Read          Action = "read"
	Artifacts     Action = "artifacts"
	Cancel        Action = "cancel"
	ConfirmCancel Action = "confirm_cancel"
	Accept        Action = "accept"
)

// Authorize checks the exact subject, operation and requested action against
// live policy. Accept also checks every returned artifact before disclosure.
type Authorize func(context.Context, platform.Scope, verification.Subject, verification.Run, Action) (Session, error)

type Session struct {
	Endpoint, Workspace, Environment, Token string
	Published                               bool
}

type Client struct {
	endpoint  string
	http      http.Client
	authorize Authorize
}

var _ verification.Whippet = (*Client)(nil)

func New(endpoint string, client *http.Client, authorize Authorize) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || endpoint != "https://"+u.Host || client == nil || authorize == nil {
		return nil, ErrDenied
	}
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if c.Timeout <= 0 {
		c.Timeout = 15 * time.Second
	}
	return &Client{endpoint, c, authorize}, nil
}

type binding struct {
	Operation   string `json:"operationId"`
	Workspace   string `json:"workspaceId"`
	Environment string `json:"environmentId"`
	Project     string `json:"projectRef"`
	Plan        string `json:"testPlanRef"`
	Test        string `json:"testRef"`
	Version     string `json:"testVersion"`
	Digest      string `json:"deploymentDigest"`
}

type call struct {
	*Client
	ctx     context.Context
	scope   platform.Scope
	subject verification.Subject
	run     verification.Run
	bound   binding
}

func (q *call) check(action Action) (string, error) {
	for _, v := range []pgtype.UUID{q.scope.OrganizationID, q.scope.WorkspaceID, q.scope.UserID} {
		if !v.Valid || v.Bytes[6]>>4 != 7 || v.Bytes[8]>>6 != 2 {
			return "", ErrDenied
		}
	}
	s, r := q.subject, q.run
	for _, v := range []string{s.TicketID, s.VersionID, s.RunID, s.SourceRevision, s.PlanID, s.PlanDigest, s.EnvironmentID} {
		if strings.TrimSpace(v) == "" {
			return "", ErrDenied
		}
	}
	for _, v := range []string{r.OperationID, r.GrantID, r.ProjectRef, r.TestPlanRef, r.TestRef, r.TestVersion} {
		if !id.MatchString(v) {
			return "", ErrDenied
		}
	}
	if !digest.MatchString(r.DeploymentDigest) || (action != Start && action != Lookup && !id.MatchString(r.RunRef)) {
		return "", ErrDenied
	}
	a, err := q.authorize(q.ctx, q.scope, s, r, action)
	if err != nil || a.Endpoint != q.endpoint || !id.MatchString(a.Workspace) || !id.MatchString(a.Environment) || strings.TrimSpace(a.Token) == "" || (!a.Published && action != Cancel && action != ConfirmCancel) {
		return "", ErrDenied
	}
	b := binding{r.OperationID, a.Workspace, a.Environment, r.ProjectRef, r.TestPlanRef, r.TestRef, r.TestVersion, r.DeploymentDigest}
	if q.bound != (binding{}) && q.bound != b {
		return "", ErrDenied
	}
	q.bound = b
	return a.Token, nil
}

func (q *call) request(action Action, path string, out any) error {
	token, err := q.check(action)
	if err != nil {
		return err
	}
	method := http.MethodGet
	var body io.Reader
	if action == Start || action == Cancel {
		method = http.MethodPost
		raw, _ := json.Marshal(q.bound)
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(q.ctx, method, q.endpoint+"/api/"+path, body)
	if err != nil {
		return ErrDenied
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Cache-Control", "no-cache")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := q.http.Do(req)
	if err != nil {
		return ErrUnconfirmed
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return ErrDenied
	}
	if res.StatusCode != 200 && !(method == http.MethodPost && (res.StatusCode == 201 || res.StatusCode == 202 || (action == Cancel && res.StatusCode == 204))) {
		return ErrUnconfirmed
	}
	if out == nil {
		return nil
	}
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit || !unique(json.NewDecoder(bytes.NewReader(raw))) {
		return ErrUnconfirmed
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		return ErrUnconfirmed
	}
	return nil
}

// Reject null and duplicate fields, including case aliases accepted by encoding/json.
func unique(d *json.Decoder) bool {
	t, err := d.Token()
	if err != nil || t == nil {
		return false
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return true
	}
	seen := map[string]bool{}
	for d.More() {
		if t == json.Delim('{') {
			k, err := d.Token()
			name, ok := k.(string)
			name = strings.ToUpper(name)
			if err != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
		}
		if !unique(d) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}
