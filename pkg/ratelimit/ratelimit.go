// Package ratelimit counts events (e.g. failed logins) per key inside a fixed window. Use the
// Redis implementation when the backend runs as more than one instance; the in-memory one is only
// correct for a single process.
package ratelimit

import (
	"context"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// Rule is "at most Max events per Window".
type Rule struct {
	Name   string
	Max    int
	Window time.Duration
}

// Counter tracks events per key for a set of rules.
type Counter interface {
	// Blocked reports whether key already reached rule.Max inside the current window.
	Blocked(ctx context.Context, rule Rule, key string) (bool, error)
	// Hit records one event for key.
	Hit(ctx context.Context, rule Rule, key string) error
	// Reset clears the counter for key.
	Reset(ctx context.Context, rule Rule, key string) error
}

// ---------------------------------------------------------------------------------------------
// In-memory

type window struct {
	count   int
	resetAt time.Time
}

// Memory is a process-local Counter. Expired entries are swept periodically.
type Memory struct {
	mu        sync.Mutex
	now       func() time.Time
	entries   map[string]window
	lastSweep time.Time
}

func NewMemory() *Memory {
	return &Memory{now: time.Now, entries: make(map[string]window)}
}

// SetClock overrides the time source (tests only).
func (m *Memory) SetClock(now func() time.Time) { m.now = now }

func memKey(rule Rule, key string) string { return rule.Name + "|" + strings.ToLower(key) }

func (m *Memory) Blocked(_ context.Context, rule Rule, key string) (bool, error) {
	if rule.Max <= 0 || key == "" {
		return false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[memKey(rule, key)]
	if !ok || !m.now().Before(e.resetAt) {
		return false, nil
	}
	return e.count >= rule.Max, nil
}

func (m *Memory) Hit(_ context.Context, rule Rule, key string) error {
	if rule.Max <= 0 || key == "" {
		return nil
	}
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(now)
	k := memKey(rule, key)
	e, ok := m.entries[k]
	if !ok || !now.Before(e.resetAt) {
		m.entries[k] = window{count: 1, resetAt: now.Add(rule.Window)}
		return nil
	}
	e.count++
	m.entries[k] = e
	return nil
}

func (m *Memory) Reset(_ context.Context, rule Rule, key string) error {
	m.mu.Lock()
	delete(m.entries, memKey(rule, key))
	m.mu.Unlock()
	return nil
}

func (m *Memory) sweep(now time.Time) {
	if now.Sub(m.lastSweep) < time.Minute {
		return
	}
	m.lastSweep = now
	for k, e := range m.entries {
		if !now.Before(e.resetAt) {
			delete(m.entries, k)
		}
	}
}

// ---------------------------------------------------------------------------------------------
// Redis

// Redis is a Counter shared by every backend instance.
type Redis struct {
	client *goredis.Client
	prefix string
}

func NewRedis(client *goredis.Client) *Redis {
	return &Redis{client: client, prefix: "siakad:ratelimit:"}
}

func (r *Redis) key(rule Rule, key string) string {
	return r.prefix + rule.Name + ":" + strings.ToLower(key)
}

func (r *Redis) Blocked(ctx context.Context, rule Rule, key string) (bool, error) {
	if rule.Max <= 0 || key == "" {
		return false, nil
	}
	n, err := r.client.Get(ctx, r.key(rule, key)).Int()
	if err == goredis.Nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return n >= rule.Max, nil
}

func (r *Redis) Hit(ctx context.Context, rule Rule, key string) error {
	if rule.Max <= 0 || key == "" {
		return nil
	}
	k := r.key(rule, key)
	pipe := r.client.TxPipeline()
	pipe.Incr(ctx, k)
	pipe.ExpireNX(ctx, k, rule.Window)
	_, err := pipe.Exec(ctx)
	return err
}

func (r *Redis) Reset(ctx context.Context, rule Rule, key string) error {
	return r.client.Del(ctx, r.key(rule, key)).Err()
}
