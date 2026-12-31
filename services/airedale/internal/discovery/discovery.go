// Package discovery caches synthetic catalog availability only. Callers must
// independently recheck identity, workspace, source, grants, revocation and
// actual capacity for every operation, including hits and before sending.
package discovery

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Scope identifies the exact candidate set including its source revision.
type Key struct {
	Workspace, Connection, Scope string
	Version                      int64
}

func (key Key) valid() bool {
	return strings.TrimSpace(key.Workspace) != "" && strings.TrimSpace(key.Connection) != "" &&
		strings.TrimSpace(key.Scope) != "" && key.Version > 0
}

// State describes catalog synchronization. Ready also requires an online
// candidate. A successful discovery can thus report an offline instance.
type Status struct {
	Ready                   bool
	LastSuccess, ValidUntil time.Time
	State                   string
}

var Default = New()

type Cache struct {
	mu                    sync.Mutex
	entries               map[Key]*entry
	ttl, timeout, backoff time.Duration
}

func New() *Cache {
	return &Cache{entries: make(map[Key]*entry), ttl: time.Minute, timeout: 2 * time.Second, backoff: time.Second}
}

type entry struct {
	status          Status
	probing         atomic.Bool
	adapter         *Synthetic
	sequence        uint64
	online          bool
	probe           func(context.Context) (bool, error)
	idleUntil, next time.Time
	delay           time.Duration
	timer           *time.Timer
	done            chan struct{}
	cancel          context.CancelFunc
}

// Resolve activates a key and keeps it warm for three idle TTLs. The probe
// must read only synthetic state, honor cancellation and never capture a
// transaction or request. A caller's cancellation stops only its own wait.
// Endpoint failures are returned as catalog states, not request errors.
func (c *Cache) Resolve(ctx context.Context, key Key, probe func(context.Context) (bool, error)) (Status, error) {
	if !key.valid() || probe == nil {
		return Status{}, errors.New("discovery: invalid key or probe")
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	c.mu.Lock()
	e := c.entries[key]
	if e == nil {
		e = &entry{}
		c.entries[key] = e
	}
	now := time.Now()
	if e.adapter == nil {
		e.probe = probe
	}
	e.idleUntil = now.Add(3 * c.ttl)
	c.refresh(key, e, now)
	done := e.done
	s := e.status
	c.mu.Unlock()
	if done != nil {
		select {
		case <-ctx.Done():
			return Status{}, ctx.Err()
		case <-done:
		}
		c.mu.Lock()
		if c.entries[key] != e {
			s = Status{State: "never"}
		} else {
			s = e.snapshot()
		}
		c.mu.Unlock()
	}
	if err := ctx.Err(); err != nil {
		return Status{}, err
	}
	return s, nil
}

// Peek never initiates discovery.
func (c *Cache) Peek(key Key) Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[key]
	if e == nil {
		return Status{State: "never"}
	}
	return e.snapshot()
}

func (e *entry) snapshot() Status {
	s := e.status
	if s.State == "ready" && !time.Now().Before(s.ValidUntil) {
		s.State = "stale"
		s.Ready = false
	}
	return s
}

// Forget removes a disabled binding and fences late completions.
func (c *Cache) Forget(key Key) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.entries[key]; e != nil {
		delete(c.entries, key)
		if e.timer != nil {
			e.timer.Stop()
		}
		if e.cancel != nil {
			e.cancel()
		}
	}
}

// Called under mu. Each active key owns one scheduled refresh or one flight.
func (c *Cache) refresh(key Key, e *entry, now time.Time) {
	if e.done != nil || now.Before(e.next) {
		return
	}
	if e.adapter == nil && !now.Before(e.idleUntil) {
		delete(c.entries, key)
		return
	}
	if e.timer != nil {
		e.timer.Stop()
	}
	e.done = make(chan struct{})
	e.status.State = "syncing"
	e.status.Ready = false
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	e.cancel = cancel
	go c.run(ctx, key, e, e.sequence, e.probe)
}

func (c *Cache) run(ctx context.Context, key Key, e *entry, sequence uint64, probe func(context.Context) (bool, error)) {
	type result struct {
		online bool
		err    error
	}
	ch := make(chan result, 1)
	go func() {
		// A misbehaving adapter can outlive cancellation. Do not pile up
		// additional calls while it is still running.
		if !e.probing.CompareAndSwap(false, true) {
			ch <- result{err: context.DeadlineExceeded}
			return
		}
		var outcome result
		defer func() {
			if recover() != nil {
				outcome = result{err: errors.New("discovery: adapter panicked")}
			}
			e.probing.Store(false)
			ch <- outcome
		}()
		outcome.online, outcome.err = probe(ctx)
	}()
	var r result
	select {
	case r = <-ch:
	case <-ctx.Done():
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	defer e.cancel()
	close(e.done)
	e.done = nil
	if c.entries[key] != e {
		return
	}
	now := time.Now()
	if ctx.Err() != nil || r.err != nil {
		e.status.State = "failed"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(r.err, context.DeadlineExceeded) {
			e.status.State = "timeout"
		}
		e.delay = min(c.ttl, max(c.backoff, 2*e.delay))
		e.next = now.Add(e.delay)
	} else {
		e.delay = 0
		e.next = now.Add(c.ttl)
		if sequence != e.sequence {
			r.online = e.online
		}
		e.status = Status{Ready: r.online, State: "ready", LastSuccess: now, ValidUntil: e.next}
	}
	e.timer = time.AfterFunc(time.Until(e.next), func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.entries[key] == e {
			c.refresh(key, e, time.Now())
		}
	})
}
