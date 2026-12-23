package daemon_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/protocol"
)

func planOf(t *testing.T, c *client.Client, refresh bool, agent string) *protocol.Usage {
	t.Helper()
	plans, err := c.UsagePlans(ctxT(t), refresh)
	if err != nil {
		t.Fatal(err)
	}
	for i := range plans {
		if plans[i].Agent == agent {
			return &plans[i]
		}
	}
	return nil
}

// An agent's plan usage outlives its sessions and the daemon; refresh
// reads codex's again from its rollout files; windows that started over
// are not shown.
func TestUsagePlans(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	c, p, stop := startDaemon(t)
	ctx := ctxT(t)
	if got, err := c.UsagePlans(ctx, true); err != nil || len(got) != 0 {
		t.Fatalf("plans before any report: %+v, %v", got, err)
	}
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	events := eventStream(t, c, "")
	resets := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second)
	if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &protocol.Usage{Agent: "claude",
		FiveHour: &protocol.UsageWindow{UsedPct: 59, ResetsAt: resets},
		Weekly:   &protocol.UsageWindow{UsedPct: 20, ResetsAt: time.Now().Add(-time.Minute)}, // started over
		CostUSD:  f64(1), ContextPct: f64(30)}}); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, events, "usage.plans.changed", func(e protocol.Event) bool { return e.Type == protocol.EventUsagePlans })
	u := planOf(t, c, false, "claude")
	if u == nil || u.FiveHour == nil || u.FiveHour.UsedPct != 59 || !u.FiveHour.ResetsAt.Equal(resets) ||
		u.Weekly != nil || u.CostUSD != nil || u.ContextPct != nil {
		t.Fatalf("claude plan %+v", u)
	}
	// The session goes (killed, then forgotten); its agent's plan stays.
	for range 2 {
		if _, err := c.Kill(ctx, s.ID); err != nil {
			t.Fatal(err)
		}
	}
	list, err := c.Sessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list {
		if x.ID == s.ID {
			t.Fatal("session not forgotten")
		}
	}
	if u := planOf(t, c, false, "claude"); u == nil || u.FiveHour.UsedPct != 59 {
		t.Fatalf("claude plan after its session %+v", u)
	}
	// Refresh: codex's newest rollout file.
	day := filepath.Join(home, "sessions", time.Now().Format("2006/01/02"))
	if err := os.MkdirAll(day, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":63,"window_minutes":300,"resets_at":` +
		strconv.FormatInt(time.Now().Add(2*time.Hour).Unix(), 10) + `}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-x-019b-a.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	// Written by codex 3 hours ago: the refresh keeps that time, not its own.
	old := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(filepath.Join(day, "rollout-2026-x-019b-a.jsonl"), old, old); err != nil {
		t.Fatal(err)
	}
	if u := planOf(t, c, false, "codex"); u != nil {
		t.Fatalf("codex plan without a refresh %+v", u)
	}
	if u := planOf(t, c, true, "codex"); u == nil || u.FiveHour == nil || u.FiveHour.UsedPct != 63 || !u.At.Equal(old) {
		t.Fatalf("codex plan after a refresh %+v, want written at %v", u, old)
	}
	stop()

	// A restart keeps both.
	c2, _ := restartDaemon(t, p)
	if u := planOf(t, c2, false, "claude"); u == nil || u.FiveHour == nil || u.FiveHour.UsedPct != 59 {
		t.Fatalf("claude plan after a restart %+v", u)
	}
	if u := planOf(t, c2, false, "codex"); u == nil || u.FiveHour == nil || u.FiveHour.UsedPct != 63 {
		t.Fatalf("codex plan after a restart %+v", u)
	}
	// usage.enabled off: the UIs are told, and there is nothing.
	events2 := eventStream(t, c2, "")
	st, err := c2.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st.Usage.Enabled = false
	if _, err := c2.SaveSettings(ctx, st); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, events2, "usage.plans.changed (off)", func(e protocol.Event) bool { return e.Type == protocol.EventUsagePlans })
	if got, err := c2.UsagePlans(ctx, true); err != nil || len(got) != 0 {
		t.Fatalf("plans with usage off: %+v, %v", got, err)
	}
}
