package daemon_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/notifycmd"
	"github.com/elionaz/panal/internal/protocol"
)

func f64(v float64) *float64 { return &v }

func TestSessionUsage(t *testing.T) {
	c, _, _ := startDaemon(t)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	if s.Usage != nil {
		t.Fatalf("usage before any report: %+v", s.Usage)
	}
	resets := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	report := protocol.Usage{Agent: "claude", CostUSD: f64(1.234), ContextPct: f64(42.4),
		FiveHour: &protocol.UsageWindow{UsedPct: 63.2, ResetsAt: resets}, Weekly: &protocol.UsageWindow{UsedPct: 150}}
	events := eventStream(t, c, "")
	// The same report twice: one event.
	for range 2 {
		if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &report}); err != nil {
			t.Fatal(err)
		}
	}
	e := waitEvent(t, events, "session.usage", func(e protocol.Event) bool { return e.Type == protocol.EventSessionUsage })
	if e.SessionID != s.ID || e.Usage == nil || e.Usage.FiveHour == nil || e.Usage.FiveHour.UsedPct != 63.2 ||
		!e.Usage.FiveHour.ResetsAt.Equal(resets) || e.Usage.Weekly == nil || e.Usage.Weekly.UsedPct != 100 {
		t.Fatalf("event %+v (usage %+v)", e, e.Usage)
	}
	deadline := time.After(300 * time.Millisecond)
	for wait := true; wait; {
		select {
		case e := <-events:
			if e.Type == protocol.EventSessionUsage {
				t.Fatalf("second event for the same usage: %+v", e.Usage)
			}
		case <-deadline:
			wait = false
		}
	}
	got := findSession(t, c, s.ID).Usage
	if got == nil || got.Agent != "claude" || got.CostUSD == nil || *got.CostUSD != 1.234 || got.ContextPct == nil || *got.ContextPct != 42.4 {
		t.Fatalf("session usage %+v", got)
	}
	// A change is announced; a report with nothing usable is ignored.
	report.ContextPct = f64(80)
	if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &report}); err != nil {
		t.Fatal(err)
	}
	e = waitEvent(t, events, "session.usage change", func(e protocol.Event) bool { return e.Type == protocol.EventSessionUsage })
	if e.Usage.ContextPct == nil || *e.Usage.ContextPct != 80 {
		t.Fatalf("changed event %+v", e.Usage)
	}
	if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &protocol.Usage{Agent: "claude"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &protocol.Usage{Agent: "evil", CostUSD: f64(1)}}); err != nil {
		t.Fatal(err)
	}
	if got := findSession(t, c, s.ID).Usage; got == nil || got.Agent != "claude" || *got.ContextPct != 80 {
		t.Fatalf("after empty / unknown reports %+v", got)
	}
}

// Claude Code's status line (notify --statusline) reaches the daemon.
func TestStatusLineReportsUsage(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir()) // no status line of the user's
	t.Setenv("PANAL_STATUSLINE_CHAINED", "")
	c, p, _ := startDaemon(t)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	events := eventStream(t, c, "")
	payload := `{"cost":{"total_cost_usd":0.5},"rate_limits":{"five_hour":{"used_percentage":12,"resets_at":1796493600}}}`
	var out bytes.Buffer
	if err := notifycmd.Run([]string{"--session", s.ID, "--sock", p.Socket(), "--statusline"}, strings.NewReader(payload), &out, &out); err != nil {
		t.Fatal(err)
	}
	e := waitEvent(t, events, "session.usage", func(e protocol.Event) bool { return e.Type == protocol.EventSessionUsage })
	if e.SessionID != s.ID || e.Usage.FiveHour == nil || e.Usage.FiveHour.UsedPct != 12 || *e.Usage.CostUSD != 0.5 {
		t.Fatalf("event %+v", e.Usage)
	}
	if out.Len() != 0 {
		t.Fatalf("printed %q", out.String())
	}
}

// codex's turn-end hook (notify --from-hook codex) reads the plan limits
// from the conversation's rollout file.
func TestCodexHookReportsUsage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	c, p, _ := startDaemon(t)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	thread := "019a1b2c-3d4e-7f00-8a9b-0c1d2e3f4a5b"
	now := time.Now()
	dir := filepath.Join(home, "sessions", now.Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"timestamp":"x","type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"primary":{"used_percent":33,"window_minutes":300,"resets_at":1796493600},"secondary":{"used_percent":8,"window_minutes":10080,"resets_at":1796900000}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout-"+now.Format("2006-01-02T15-04-05")+"-"+thread+".jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	events := eventStream(t, c, "")
	payload := `{"type":"agent-turn-complete","thread-id":"` + thread + `","turn-id":"t1","cwd":"/x","input-messages":["hi"],"last-assistant-message":"done"}`
	var out bytes.Buffer
	if err := notifycmd.Run([]string{"--session", s.ID, "--sock", p.Socket(), "--from-hook", "codex", payload}, strings.NewReader(""), &out, &out); err != nil {
		t.Fatal(err)
	}
	e := waitEvent(t, events, "session.usage", func(e protocol.Event) bool { return e.Type == protocol.EventSessionUsage })
	if e.SessionID != s.ID || e.Usage.Agent != "codex" || e.Usage.FiveHour == nil || e.Usage.FiveHour.UsedPct != 33 ||
		e.Usage.Weekly == nil || e.Usage.Weekly.UsedPct != 8 {
		t.Fatalf("event %+v", e.Usage)
	}
}

// opencode's plugin reports what the session's steps cost.
func TestOpencodeHookReportsCost(t *testing.T) {
	c, p, _ := startDaemon(t)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	events := eventStream(t, c, "")
	payload := `{"event":"usage","sessionID":"ses_01dc6e014ffeNfBVUYDRvNkIJv","costUsd":0.4213}`
	var out bytes.Buffer
	if err := notifycmd.Run([]string{"--session", s.ID, "--sock", p.Socket(), "--from-hook", "opencode"}, strings.NewReader(payload), &out, &out); err != nil {
		t.Fatal(err)
	}
	e := waitEvent(t, events, "session.usage", func(e protocol.Event) bool { return e.Type == protocol.EventSessionUsage })
	if e.SessionID != s.ID || e.Usage.Agent != "opencode" || e.Usage.CostUSD == nil || *e.Usage.CostUSD != 0.4213 ||
		e.Usage.FiveHour != nil || e.Usage.ContextPct != nil {
		t.Fatalf("event %+v", e.Usage)
	}
	info, err := c.Sessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range info {
		if i.ID == s.ID && (i.State != "running" || i.AttentionKind != "") {
			t.Fatalf("a cost report changed the state: %+v", i)
		}
	}
}

// With usage.enabled off, reports are ignored.
func TestUsageOff(t *testing.T) {
	c, p, _ := startDaemon(t)
	if err := os.WriteFile(p.Settings(), []byte("usage:\n  enabled: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &protocol.Usage{Agent: "claude", CostUSD: f64(1)}})
	if err != nil {
		t.Fatal(err)
	}
	if info.Usage != nil || findSession(t, c, s.ID).Usage != nil {
		t.Fatalf("usage kept with usage.enabled off: %+v", info.Usage)
	}
}
