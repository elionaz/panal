package daemon_test

import (
	"bytes"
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
