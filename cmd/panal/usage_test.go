package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/protocol"
)

func TestWriteUsage(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	f := func(v float64) *float64 { return &v }
	ss := []protocol.SessionInfo{
		{ID: "a1", Name: "Refactor", ProfileID: "claude", Usage: &protocol.Usage{Agent: "claude", ContextPct: f(42), CostUSD: f(1.5),
			FiveHour: &protocol.UsageWindow{UsedPct: 63.4, ResetsAt: now.Add(2*time.Hour + 9*time.Minute + 30*time.Second)},
			Weekly:   &protocol.UsageWindow{UsedPct: 21}, At: now.Add(-time.Minute)}},
		// Older report of the same account: not the plan row.
		{ID: "b2", ProfileID: "claude", Usage: &protocol.Usage{Agent: "claude", ContextPct: f(5),
			FiveHour: &protocol.UsageWindow{UsedPct: 10, ResetsAt: now.Add(time.Hour)}, At: now.Add(-time.Hour)}},
		{ID: "c3", ProfileID: "shell"},
	}
	var out bytes.Buffer
	if err := writeUsage(&out, ss, nil, now); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"claude  63% (resets in 2h10m)  21%", "1m ago", "a1       Refactor", "42%      $1.50", "b2       claude    claude  5%       -"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "c3") {
		t.Errorf("a session without usage is listed:\n%s", got)
	}

	// A window that already started over isn't a plan limit any more.
	out.Reset()
	ss[0].Usage.FiveHour.ResetsAt = now.Add(-time.Second)
	ss[0].Usage.Weekly = nil
	ss = ss[:1]
	if err := writeUsage(&out, ss, nil, now); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "5-HOUR") {
		t.Errorf("stale window shown:\n%s", out.String())
	}

	// codex free: one 30-day window, said so.
	out.Reset()
	codex := []protocol.SessionInfo{{ID: "d4", ProfileID: "codex", Usage: &protocol.Usage{Agent: "codex",
		Weekly: &protocol.UsageWindow{UsedPct: 4, Minutes: 30 * 24 * 60, ResetsAt: now.Add(29 * 24 * time.Hour)}, At: now}}}
	if err := writeUsage(&out, codex, nil, now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "codex  -       4% of 30d (resets in 29d0h)") {
		t.Errorf("30-day window:\n%s", out.String())
	}

	// What the daemon kept of an agent whose sessions are gone; a newer
	// session report of the same agent wins.
	out.Reset()
	kept := []protocol.Usage{{Agent: "claude", FiveHour: &protocol.UsageWindow{UsedPct: 59}, At: now.Add(-time.Hour)}}
	if err := writeUsage(&out, nil, kept, now); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "claude  59%") || strings.Contains(got, "SESSION") || strings.Contains(got, "No usage") {
		t.Errorf("kept plan only:\n%s", got)
	}
	out.Reset()
	if err := writeUsage(&out, codex, append(kept, protocol.Usage{Agent: "codex", Weekly: &protocol.UsageWindow{UsedPct: 1}, At: now.Add(-time.Hour)}), now); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "claude  59%") || !strings.Contains(got, "4% of 30d") {
		t.Errorf("kept plans and a newer session report:\n%s", got)
	}

	out.Reset()
	if err := writeUsage(&out, nil, nil, now); err != nil || !strings.Contains(out.String(), "No usage reported yet") {
		t.Fatalf("empty: %q %v", out.String(), err)
	}
}
