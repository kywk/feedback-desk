package discovery

import (
	"context"
	"errors"
	"time"
)

// Capabilities mirrors AdapterCapabilities. Optional operations are independent.
type Capabilities struct {
	Channel, Handshake                                 string
	DynamicSkills, Query, Cancel, Subscribe, Heartbeat bool
}

// Synthetic represents one enabled binding. It has no network or model client.
type Synthetic struct {
	cache        *Cache
	key          Key
	capabilities Capabilities
}

// Activate starts discovery immediately and periodically until Forget.
// The same probe restrictions as Resolve apply.
func (c *Cache) Activate(key Key, caps Capabilities, probe func(context.Context) (bool, error)) (*Synthetic, error) {
	switch caps.Channel {
	case "corgi", "a2a_1.0":
		if caps.Handshake != "push" {
			return nil, errors.New("discovery: expected push")
		}
	case "mcp", "bridge":
		if caps.Handshake != "pull" {
			return nil, errors.New("discovery: expected pull")
		}
	default:
		return nil, errors.New("discovery: invalid channel")
	}
	if !key.valid() || probe == nil {
		return nil, errors.New("discovery: invalid key or probe")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if old := c.entries[key]; old != nil {
		if old.adapter != nil {
			if old.adapter.capabilities != caps {
				return nil, errors.New("discovery: changed capabilities require a new revision")
			}
			return old.adapter, nil
		}
	} else {
		c.entries[key] = &entry{}
	}
	a := &Synthetic{cache: c, key: key, capabilities: caps}
	e := c.entries[key]
	e.adapter = a
	e.probe = probe
	c.refresh(key, e, time.Now())
	return a, nil
}

// Heartbeat and Notify use a shared monotonic source sequence. Neither
// extends catalog validity, clears backoff nor creates an authorization.
func (a *Synthetic) Heartbeat(sequence uint64) bool {
	return a.capabilities.Heartbeat && a.signal(sequence, true)
}

func (a *Synthetic) Notify(sequence uint64, online bool) bool {
	return a.capabilities.Subscribe && a.signal(sequence, online)
}

func (a *Synthetic) signal(sequence uint64, online bool) bool {
	c := a.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[a.key]
	if e == nil || e.adapter != a || e.sequence >= sequence {
		return false
	}
	e.sequence = sequence
	e.online = online
	if e.status.State == "ready" && time.Now().Before(e.status.ValidUntil) {
		e.status.Ready = online
	}
	return true
}

// Capabilities returns the current binding's declared features, never
// inferring query, cancellation or dynamic skill support from the channel.
func (a *Synthetic) Capabilities() (Capabilities, bool) {
	c := a.cache
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.entries[a.key]; e != nil && e.adapter == a {
		return a.capabilities, true
	}
	return Capabilities{}, false
}
