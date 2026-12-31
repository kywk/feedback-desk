package discovery

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

var sample = Key{"workspace", "endpoint", "scope@1", 1}

func online(context.Context) (bool, error) { return true, nil }

func TestKeys(t *testing.T) {
	c := New()
	calls := atomic.Int32{}
	probe := func(context.Context) (bool, error) { calls.Add(1); return true, nil }
	for i, k := range []Key{sample, {"other", "endpoint", "scope@1", 1}, {"workspace", "other", "scope@1", 1}, {"workspace", "endpoint", "scope@2", 1}, {"workspace", "endpoint", "scope@1", 2}} {
		defer c.Forget(k)
		for range 2 {
			s, err := c.Resolve(t.Context(), k, probe)
			if err != nil || !s.Ready || s.ValidUntil.Sub(s.LastSuccess) != c.ttl || int(calls.Load()) != i+1 {
				t.Fatal(k, s, err, calls.Load())
			}
		}
	}
	for _, k := range []Key{{" ", "x", "s", 1}, {"w", "", "s", 1}, {"w", "x", "", 1}, {"w", "x", "s", 0}} {
		if _, err := c.Resolve(t.Context(), k, probe); err == nil {
			t.Fatal(k)
		}
	}
	if _, err := c.Resolve(t.Context(), sample, nil); err == nil {
		t.Fatal("nil probe")
	}
}

func TestSharedFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New()
		defer c.Forget(sample)
		gate := make(chan struct{})
		var calls atomic.Int32
		probe := func(context.Context) (bool, error) { calls.Add(1); <-gate; return true, nil }
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			if _, err := c.Resolve(ctx, sample, probe); err != context.Canceled {
				t.Error(err)
			}
		}()
		synctest.Wait()
		for range 100 {
			go func() {
				s, err := c.Resolve(t.Context(), sample, probe)
				if err != nil || !s.Ready {
					t.Error(s, err)
				}
			}()
		}
		cancel()
		synctest.Wait()
		if c.Peek(sample).State != "syncing" || calls.Load() != 1 {
			t.Fatal(c.Peek(sample), calls.Load())
		}
		close(gate)
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatal(calls.Load())
		}
	})
}

func TestBackgroundExpiryAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New()
		defer c.Forget(sample)
		var count atomic.Int32
		probe := func(context.Context) (bool, error) {
			calls := count.Add(1)
			if calls == 2 || calls == 3 {
				return true, errors.New("unreachable")
			}
			return calls > 1, nil
		}
		first, err := c.Resolve(t.Context(), sample, probe)
		if err != nil || first.Ready || first.State != "ready" {
			t.Fatal(first, err)
		}
		time.Sleep(c.ttl)
		synctest.Wait()
		s, err := c.Resolve(t.Context(), sample, probe)
		if err != nil || s.Ready || s.State != "failed" || s.LastSuccess != first.LastSuccess || count.Load() != 2 {
			t.Fatal(s, err, count.Load())
		}
		time.Sleep(2 * c.backoff)
		synctest.Wait()
		if count.Load() != 3 || c.Peek(sample).Ready {
			t.Fatal(count.Load())
		}
		time.Sleep(c.backoff)
		synctest.Wait()
		if count.Load() != 4 || !c.Peek(sample).Ready {
			t.Fatal(count.Load())
		}
		time.Sleep(3 * c.ttl)
		synctest.Wait()
		if c.Peek(sample).State != "never" {
			t.Fatal("idle key retained")
		}
	})
}

func TestTimeoutAndForget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New()
		other := sample
		other.Connection = "healthy"
		defer c.Forget(other)
		blocked := make(chan struct{})
		go func() {
			s, err := c.Resolve(t.Context(), sample, func(context.Context) (bool, error) { <-blocked; return true, nil })
			if err != nil || s.Ready || s.State != "timeout" {
				t.Error(s, err)
			}
		}()
		synctest.Wait()
		s, err := c.Resolve(t.Context(), other, online)
		if err != nil || !s.Ready || c.Peek(sample).State != "syncing" {
			t.Fatal(s, err)
		}
		time.Sleep(c.timeout)
		synctest.Wait()
		c.Forget(sample)
		close(blocked)
		synctest.Wait()
		if c.Peek(sample).State != "never" {
			t.Fatal("late result")
		}
	})
}

func TestActivationAndSignals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New()
		defer c.Forget(sample)
		caps := Capabilities{Channel: "mcp", Handshake: "pull", Subscribe: true, Heartbeat: true}
		gate := make(chan struct{})
		a, err := c.Activate(sample, caps, func(context.Context) (bool, error) { <-gate; return true, nil })
		if err != nil || !a.Notify(2, false) || a.Heartbeat(1) {
			t.Fatal(err)
		}
		close(gate)
		synctest.Wait()
		s := c.Peek(sample)
		if s.Ready || s.State != "ready" || !a.Heartbeat(3) || !c.Peek(sample).Ready || c.Peek(sample).ValidUntil != s.ValidUntil {
			t.Fatal(s)
		}
		time.Sleep(4 * c.ttl)
		synctest.Wait()
		if !c.Peek(sample).LastSuccess.After(s.LastSuccess) {
			t.Fatal("periodic discovery stopped")
		}
		c.Forget(sample)
		for _, channel := range []string{"a2a_1.0", "corgi", "bridge", "mcp"} {
			caps = Capabilities{Channel: channel, Handshake: "push"}
			if channel == "mcp" || channel == "bridge" {
				caps.Handshake = "pull"
			}
			b, err := c.Activate(sample, caps, online)
			if err != nil || a.Notify(4, false) || b.Heartbeat(1) || b.Notify(1, true) {
				t.Fatal(channel, err)
			}
			c.Forget(sample)
			caps.Handshake = "invalid"
			if _, err := c.Activate(sample, caps, online); err == nil {
				t.Fatal(channel)
			}
		}
	})
}

func TestIsolationDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New()
		defer c.Forget(sample)
		gate := make(chan struct{})
		var calls atomic.Int32
		caps := Capabilities{Channel: "bridge", Handshake: "pull", Query: true, Heartbeat: true}
		a, err := c.Activate(sample, caps, func(context.Context) (bool, error) { calls.Add(1); <-gate; return true, nil })
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := a.Capabilities(); !ok || got != caps {
			t.Fatal(got)
		}
		if again, err := c.Activate(sample, caps, online); err != nil || again != a {
			t.Fatal(err)
		}
		caps.Cancel = true
		if _, err := c.Activate(sample, caps, online); err == nil {
			t.Fatal("capability drift")
		}
		time.Sleep(c.timeout + 2*c.backoff)
		synctest.Wait()
		if !a.Heartbeat(1) || c.Peek(sample).State != "timeout" || c.Peek(sample).Ready || calls.Load() != 1 {
			t.Fatal(c.Peek(sample), calls.Load())
		}
		close(gate)
		synctest.Wait()
		if c.Peek(sample).Ready {
			t.Fatal("late result")
		}
		c.Forget(sample)
		if _, ok := a.Capabilities(); ok {
			t.Fatal("disabled binding")
		}
		s, err := c.Resolve(t.Context(), sample, func(context.Context) (bool, error) { panic("synthetic fault") })
		if err != nil || s.State != "failed" || s.Ready {
			t.Fatal(s, err)
		}
	})
}
