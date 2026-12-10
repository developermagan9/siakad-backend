package ratelimit

import (
	"context"
	"testing"
	"time"
)

func TestMemoryCounterWindow(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := NewMemory()
	m.SetClock(func() time.Time { return now })
	rule := Rule{Name: "t", Max: 3, Window: time.Minute}

	for i := 0; i < 3; i++ {
		if b, _ := m.Blocked(ctx, rule, "Key"); b {
			t.Fatalf("blocked too early at %d", i)
		}
		_ = m.Hit(ctx, rule, "key")
	}
	if b, _ := m.Blocked(ctx, rule, "KEY"); !b {
		t.Fatal("expected blocked after 3 hits (keys are case-insensitive)")
	}
	now = now.Add(61 * time.Second)
	if b, _ := m.Blocked(ctx, rule, "key"); b {
		t.Fatal("window should have expired")
	}
	_ = m.Hit(ctx, rule, "key")
	_ = m.Reset(ctx, rule, "key")
	if b, _ := m.Blocked(ctx, rule, "key"); b {
		t.Fatal("reset should clear the counter")
	}
}
