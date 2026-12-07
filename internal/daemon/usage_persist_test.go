package daemon_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/protocol"
)

// What a session reported of its usage survives a daemon restart; resumed
// without its conversation (cat: no agent integration), only the plan
// windows stay.
func TestUsageSurvivesRestart(t *testing.T) {
	c, p, stop := startDaemon(t)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	resets := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second)
	if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &protocol.Usage{Agent: "claude",
		FiveHour: &protocol.UsageWindow{UsedPct: 12, ResetsAt: resets}, CostUSD: f64(1.25), ContextPct: f64(40)}}); err != nil {
		t.Fatal(err)
	}
	// A cost change right after is kept in memory, and written when the
	// daemon stops.
	if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &protocol.Usage{Agent: "claude",
		FiveHour: &protocol.UsageWindow{UsedPct: 12, ResetsAt: resets}, CostUSD: f64(2.5), ContextPct: f64(41)}}); err != nil {
		t.Fatal(err)
	}
	stop()

	c2, _ := restartDaemon(t, p)
	u := findSession(t, c2, s.ID).Usage
	if u == nil || u.FiveHour == nil || u.FiveHour.UsedPct != 12 || !u.FiveHour.ResetsAt.Equal(resets) ||
		u.CostUSD == nil || *u.CostUSD != 2.5 || u.ContextPct == nil || *u.ContextPct != 41 {
		t.Fatalf("after restart %+v", u)
	}
	if _, err := c2.Resume(ctx, s.ID, false); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "resumed", func() bool { return findSession(t, c2, s.ID).State != "suspended" })
	u = findSession(t, c2, s.ID).Usage
	if u == nil || u.FiveHour == nil || u.FiveHour.UsedPct != 12 || u.CostUSD != nil || u.ContextPct != nil {
		t.Fatalf("after a fresh resume %+v", u)
	}
}

// A codex session starts with the account's latest plan usage from
// codex's rollout files, before any turn of its own.
func TestCodexStartsWithLatestUsage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	day := filepath.Join(home, "sessions", time.Now().Format("2006/01/02"))
	if err := os.MkdirAll(day, 0o700); err != nil {
		t.Fatal(err)
	}
	resets := time.Now().Add(20 * 24 * time.Hour).Unix()
	line := `{"type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":9,"window_minutes":43200,"resets_at":` +
		strconv.FormatInt(resets, 10) + `},"secondary":null,"plan_type":"free"}}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-x-019b-other.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	c, p, _ := startDaemon(t)
	writeProfiles(t, p.Profiles(), `
- id: fakecodex
  cmd: `+fake+`
  setup_hooks: codex
`)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "fakecodex"})
	if err != nil {
		t.Fatal(err)
	}
	var u *protocol.Usage
	waitFor(t, "codex usage", func() bool { u = findSession(t, c, s.ID).Usage; return u != nil })
	if u.Agent != "codex" || u.FiveHour != nil || u.Weekly == nil || u.Weekly.UsedPct != 9 || u.Weekly.Minutes != 43200 {
		t.Fatalf("usage %+v", u)
	}
}
