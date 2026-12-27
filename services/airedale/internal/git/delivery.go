package git

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

type merge struct {
	IID                     int64
	Project                 int64  `json:"project_id"`
	Source                  int64  `json:"source_project_id"`
	Target                  int64  `json:"target_project_id"`
	From                    string `json:"source_branch"`
	To                      string `json:"target_branch"`
	SHA, Description, State string
	Merged                  string    `json:"merge_commit_sha"`
	At                      time.Time `json:"merged_at"`
	Auto                    *bool     `json:"merge_when_pipeline_succeeds"`
	User                    struct {
		ID  int64
		Bot *bool
	} `json:"merge_user"`
}

func (d *Delivery) marker() string { return "Airedale " + d.i.OperationID + " " + d.l.RequestDigest }
func (d *Delivery) matches(m merge) bool {
	return m.IID > 0 && m.Project == d.b.ProjectID && m.Source == m.Project && m.Target == m.Project &&
		m.From == d.l.Branch && m.To == d.i.Target.Branch && m.SHA == d.l.HeadCommit &&
		m.Description == d.marker() && (m.Auto == nil || !*m.Auto)
}

func (d *Delivery) list(ctx context.Context, n int) (merge, bool) {
	var ms []merge
	h := d.api(ctx, "/merge_requests?scope=all&state=all&per_page=2&source_branch="+url.QueryEscape(d.l.Branch), nil, &ms)
	if ms == nil || len(ms) != n || len(h.Values("X-Total")) != 1 || h.Get("X-Total") != strconv.Itoa(n) || len(h.Values("X-Next-Page")) > 1 || h.Get("X-Next-Page") != "" {
		return merge{}, false
	}
	if n == 0 {
		return merge{}, true
	}
	return ms[0], d.matches(ms[0])
}

func (d *Delivery) base(ctx context.Context) bool {
	return d.check(ctx, "read") && d.project(ctx) && d.head(ctx, d.i.Target.Branch, d.i.Target.BaseCommit) && d.check(ctx, "read")
}

func (d *Delivery) Push(ctx context.Context) error {
	d.mu.Lock()
	pack := d.pack
	d.pack = nil
	d.mu.Unlock()
	if pack == nil || !d.base(ctx) {
		return ErrStopped
	}
	if _, ok := d.list(ctx, 0); !ok || !d.push(ctx, d.l, pack) {
		return ErrStopped
	}
	return d.Pushed(ctx)
}

func (d *Delivery) Pushed(ctx context.Context) error {
	if !d.base(ctx) || !d.head(ctx, d.l.Branch, d.l.HeadCommit) || !d.check(ctx, "read") {
		return ErrStopped
	}
	return nil
}

func (d *Delivery) CreateMR(ctx context.Context) (string, error) {
	d.mu.Lock()
	used := d.mrUsed
	d.mrUsed = true
	d.mu.Unlock()
	if used || d.Pushed(ctx) != nil {
		return "", ErrStopped
	}
	if _, ok := d.list(ctx, 0); !ok || !d.beforeWrite(ctx, "mr") {
		return "", ErrStopped
	}
	body, _ := json.Marshal(map[string]string{"source_branch": d.l.Branch, "target_branch": d.i.Target.Branch, "title": "Repair " + d.i.OperationID, "description": d.marker()})
	var m merge
	if d.api(ctx, "/merge_requests", body, &m) == nil || !d.matches(m) || m.State != "opened" {
		return "", ErrStopped
	}
	ref, e := d.Lookup(ctx)
	if e != nil || ref != fmt.Sprintf("mr-%d", m.IID) {
		return "", ErrStopped
	}
	return ref, nil
}

func (d *Delivery) Lookup(ctx context.Context) (string, error) {
	if d.Pushed(ctx) != nil {
		return "", ErrStopped
	}
	m, ok := d.list(ctx, 1)
	if !ok || m.State != "opened" || !d.check(ctx, "read") {
		return "", ErrStopped
	}
	return fmt.Sprintf("mr-%d", m.IID), nil
}

// Observe reports both versions, including a mismatch. Only verification
// decides whether a particular deployment can be accepted.
func (d *Delivery) Observe(ctx context.Context, ref string) (Observation, error) {
	if !d.check(ctx, "read") || !d.project(ctx) {
		return Observation{}, ErrStopped
	}
	m, ok := d.list(ctx, 1)
	if !ok || ref != fmt.Sprintf("mr-%d", m.IID) {
		return Observation{}, ErrStopped
	}
	o := Observation{EnvironmentID: d.b.EnvironmentID}
	if m.State == "opened" && d.Pushed(ctx) == nil {
		return o, nil
	}
	if m.State != "merged" || m.Auto == nil || m.User.ID <= 0 || m.User.Bot == nil || *m.User.Bot || m.At.IsZero() ||
		!oid.MatchString(m.Merged) || len(m.Merged) != len(m.SHA) || m.Merged == d.i.Target.BaseCommit ||
		!d.head(ctx, m.To, m.Merged) || !d.check(ctx, "read") {
		return Observation{}, ErrStopped
	}
	o.MergedCommit = m.Merged
	var rows []struct {
		ID          int64
		Environment struct{ Name string }
		Status, SHA string
		Finished    time.Time `json:"finished_at"`
	}
	if d.api(ctx, "/deployments?environment="+url.QueryEscape(d.b.Environment)+"&order_by=id&sort=desc&per_page=1", nil, &rows) == nil || rows == nil || len(rows) > 1 ||
		!d.head(ctx, m.To, m.Merged) || !d.check(ctx, "read") {
		return Observation{}, ErrStopped
	}
	if len(rows) == 0 {
		return o, nil
	}
	r := rows[0]
	if r.ID <= 0 || r.Environment.Name != d.b.Environment || r.Status != "success" || !oid.MatchString(r.SHA) || len(r.SHA) != len(m.SHA) || r.Finished.Before(m.At) || r.Finished.After(time.Now()) {
		return Observation{}, ErrStopped
	}
	o.DeployedCommit, o.DeployedAt = r.SHA, r.Finished
	return o, nil
}
