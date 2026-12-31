package discovery

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Run with go test -count=1 -v -run TestD07 ./internal/discovery.
// Real elapsed time, fixed synthetic workload. Queries count Resolve calls,
// not SQL. No database, network, model or production claim path is involved.
func TestD07(t *testing.T) {
	for _, scenario := range []string{"cold", "hot", "expired", "timeout", "revoked", "unknown"} {
		t.Run(scenario, func(t *testing.T) { measure(t, scenario) })
	}
}

type measurements struct {
	queue, auth, selection, confirmation, total, healthy []time.Duration
}

func (m *measurements) report(t *testing.T) {
	for _, stage := range []struct {
		name   string
		values []time.Duration
	}{
		{"queue", m.queue}, {"authorization", m.auth}, {"selection", m.selection}, {"confirmation", m.confirmation}, {"total", m.total}, {"healthy_total", m.healthy},
	} {
		v := stage.values
		if len(v) == 0 {
			continue
		}
		slices.Sort(v)
		t.Logf("%s n=%d p95=%v p99=%v", stage.name, len(v), v[(95*len(v)-1)/100], v[(99*len(v)-1)/100])
	}
}

type observation struct {
	queue, auth, selection, confirmation, total time.Duration
	outcome, target                             string
}

func measure(t *testing.T, scenario string) {
	const n = 256
	c := New()
	c.timeout = 25 * time.Millisecond
	bad := sample
	bad.Connection = "unreachable"
	defer c.Forget(sample)
	defer c.Forget(bad)
	var probes, queries, checks atomic.Int64
	healthy := func(context.Context) (bool, error) { probes.Add(1); return true, nil }
	slow := func(ctx context.Context) (bool, error) { probes.Add(1); <-ctx.Done(); return false, ctx.Err() }
	if scenario != "cold" && scenario != "timeout" {
		if s, err := c.Resolve(t.Context(), sample, healthy); err != nil || !s.Ready {
			t.Fatal(s, err)
		}
		probes.Store(0)
	}
	if scenario == "expired" {
		// Force expiration without firing the normal background refresh first.
		c.mu.Lock()
		e := c.entries[sample]
		e.timer.Stop()
		e.next = time.Now().Add(-time.Second)
		e.status.ValidUntil = e.next
		e.status.LastSuccess = e.next.Add(-c.ttl)
		c.mu.Unlock()
		if c.Peek(sample).State != "stale" {
			t.Fatal("expected stale catalog")
		}
	}
	// Synthetic grants are live and independent from the shared catalog.
	// Revoke every fourth subject after warming. Recheck before confirmation.
	var revoked [n]atomic.Bool
	if scenario == "revoked" {
		for i := 0; i < n; i += 4 {
			revoked[i].Store(true)
		}
	}
	slots := make(chan struct{}, n)
	allowed := func(i int) bool { checks.Add(1); return !revoked[i].Load() && len(slots) < cap(slots) }
	results := make([]observation, n)
	var workers, ready sync.WaitGroup
	start := make(chan struct{})
	var launched time.Time
	for i := range results {
		ready.Add(1)
		workers.Go(func() {
			ready.Done()
			<-start
			r := &results[i]
			r.queue = time.Since(launched)
			defer func() { r.total = time.Since(launched) }()
			r.outcome = "rejected"
			before := time.Now()
			ok := allowed(i)
			r.auth = time.Since(before)
			if !ok {
				return
			}
			k, probe := sample, healthy
			if scenario == "timeout" && i%4 == 0 {
				k, probe = bad, slow
			}
			before = time.Now()
			queries.Add(1)
			s, err := c.Resolve(t.Context(), k, probe)
			r.selection = time.Since(before)
			if err != nil {
				t.Error(err)
				return
			}
			if !s.Ready {
				if k != bad || s.State != "timeout" {
					t.Error(k, s)
				}
				return
			}
			before = time.Now()
			ok = allowed(i)
			r.auth += time.Since(before)
			if !ok {
				return
			}
			select {
			case slots <- struct{}{}:
			default:
				return
			}
			before = time.Now()
			// Simulate an external round trip. An uncertain send keeps its slot.
			r.target = "synthetic_agent"
			time.Sleep(100 * time.Microsecond)
			if scenario == "unknown" && i%4 == 0 {
				r.outcome = "sent_unknown"
			} else {
				r.outcome = "accepted"
				<-slots
			}
			r.confirmation = time.Since(before)
		})
	}
	ready.Wait()
	launched = time.Now()
	close(start)
	workers.Wait()
	elapsed := time.Since(launched)
	var m measurements
	counts := map[string]int{}
	targets := map[string]int{}
	for _, r := range results {
		if r.target != "" {
			targets[r.target]++
		}
		if scenario == "timeout" && r.outcome == "accepted" {
			m.healthy = append(m.healthy, r.total)
		}
		counts[r.outcome]++
		m.queue = append(m.queue, r.queue)
		m.auth = append(m.auth, r.auth)
		m.total = append(m.total, r.total)
		if r.selection > 0 {
			m.selection = append(m.selection, r.selection)
		}
		if r.confirmation > 0 {
			m.confirmation = append(m.confirmation, r.confirmation)
		}
	}
	wantProbes := map[string]int64{"cold": 1, "expired": 1, "timeout": 2}[scenario]
	wantReject, wantUnknown, wantQueries := 0, 0, int64(n)
	if scenario == "timeout" || scenario == "revoked" {
		wantReject = n / 4
	}
	if scenario == "revoked" {
		wantQueries -= n / 4
	}
	if scenario == "unknown" {
		wantUnknown = n / 4
	}
	t.Logf("attempts=%d elapsed=%v attempts/s=%.0f accepted/s=%.0f queries=%d probes=%d probes/attempt=%.6f auth_checks=%d accepted=%d rejected=%d sent_unknown=%d confirmations=%d control_model_calls=%d", n, elapsed, n/elapsed.Seconds(), float64(counts["accepted"])/elapsed.Seconds(), queries.Load(), probes.Load(), float64(probes.Load())/n, checks.Load(), counts["accepted"], counts["rejected"], counts["sent_unknown"], targets["synthetic_agent"], targets["control_model"])
	m.report(t)
	if targets["control_model"] != 0 || targets["synthetic_agent"] != n-wantReject || probes.Load() != wantProbes || queries.Load() != wantQueries || counts["rejected"] != wantReject || counts["sent_unknown"] != wantUnknown || len(slots) != wantUnknown || counts["accepted"] != n-wantReject-wantUnknown || checks.Load() != int64(2*n-wantReject) {
		t.Fatal("unexpected synthetic dispatch counters")
	}
}
