package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Lines as codex writes them (codex-rs/history rollout_payload: an EventMsg
// is {"type":"event_msg","payload":<the event, tagged by "type">}).
const (
	codexMeta   = `{"timestamp":"2026-12-04T12:00:00.000Z","type":"session_meta","payload":{"id":"019a-thread","cwd":"/p"}}`
	codexTokens = `{"timestamp":"2026-12-04T12:01:00.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":10,"cached_input_tokens":0,"output_tokens":5,"reasoning_output_tokens":0,"total_tokens":15},"last_token_usage":{"input_tokens":10,"cached_input_tokens":0,"output_tokens":5,"reasoning_output_tokens":0,"total_tokens":15},"model_context_window":272000},"rate_limits":{"limit_id":"codex","primary":{"used_percent":%s,"window_minutes":300,"resets_at":1796493600},"secondary":{"used_percent":7,"window_minutes":10080,"resets_at":1796900000},"credits":null,"plan_type":"plus"}}}`
	codexNoRL   = `{"timestamp":"2026-12-04T12:02:00.000Z","type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":null}}`
	codexMsg    = `{"timestamp":"2026-12-04T12:02:30.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"mentions token_count and rate_limits"}]}}`
)

func writeRollout(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCodexUsage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rollout.jsonl")
	// The newest token_count with rate limits wins; later lines without
	// them (an API key, a turn that failed) don't hide it.
	writeRollout(t, p, codexMeta, strings.Replace(codexTokens, "%s", "10", 1), strings.Replace(codexTokens, "%s", "12.5", 1), codexNoRL, codexMsg)
	u, ok := CodexUsage(p)
	if !ok || u.Agent != AgentCodex || u.FiveHour == nil || u.FiveHour.UsedPct != 12.5 ||
		!u.FiveHour.ResetsAt.Equal(time.Unix(1796493600, 0)) || u.Weekly == nil || u.Weekly.UsedPct != 7 {
		t.Fatalf("usage %+v (%+v %+v) %v", u, u.FiveHour, u.Weekly, ok)
	}
	if u.CostUSD != nil || u.ContextPct != nil {
		t.Fatalf("codex reports no cost or context here: %+v", u)
	}

	// Windows in the other order: the shorter one is still the 5-hour one.
	swapped := strings.Replace(strings.Replace(strings.Replace(codexTokens, "%s", "40", 1), `"window_minutes":300`, `"window_minutes":X`, 1), `"window_minutes":10080`, `"window_minutes":300`, 1)
	swapped = strings.Replace(swapped, `"window_minutes":X`, `"window_minutes":10080`, 1)
	writeRollout(t, p, swapped)
	if u, ok := CodexUsage(p); !ok || u.FiveHour.UsedPct != 7 || u.Weekly.UsedPct != 40 {
		t.Fatalf("swapped %+v %+v", u.FiveHour, u.Weekly)
	}

	// codex free: only a 30-day primary window, the long one.
	free := `{"timestamp":"2026-12-05T10:00:00.000Z","type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"limit_id":"codex","limit_name":null,"primary":{"used_percent":0.0,"window_minutes":43200,"resets_at":1799075157},"secondary":null,"credits":{"has_credits":false,"unlimited":false,"balance":null},"plan_type":"free"}}}`
	writeRollout(t, p, codexMeta, free)
	if u, ok := CodexUsage(p); !ok || u.FiveHour != nil || u.Weekly == nil || u.Weekly.Minutes != 43200 || u.Weekly.UsedPct != 0 ||
		!u.Weekly.ResetsAt.Equal(time.Unix(1799075157, 0)) {
		t.Fatalf("free %+v %+v %v", u.FiveHour, u.Weekly, ok)
	}

	// Only the end of a long file is read.
	pad := strings.Repeat(codexMsg+"\n", codexTail/len(codexMsg)+10)
	writeRollout(t, p, strings.Replace(codexTokens, "%s", "99", 1), pad+strings.Replace(codexTokens, "%s", "3", 1))
	if u, ok := CodexUsage(p); !ok || u.FiveHour.UsedPct != 3 {
		t.Fatalf("long file %+v %v", u.FiveHour, ok)
	}

	for name, lines := range map[string][]string{"no limits": {codexMeta, codexNoRL}, "empty": {""}} {
		writeRollout(t, p, lines...)
		if _, ok := CodexUsage(p); ok {
			t.Errorf("%s: usage found", name)
		}
	}
	if _, ok := CodexUsage(filepath.Join(t.TempDir(), "missing.jsonl")); ok {
		t.Fatal("missing file: usage found")
	}
}

func TestCodexWindows(t *testing.T) {
	w := func(m int64) *codexWindow {
		p := 1.0
		if m < 0 {
			return &codexWindow{UsedPercent: &p}
		}
		return &codexWindow{UsedPercent: &p, WindowMinutes: &m}
	}
	five, week, month, unknown := w(300), w(10080), w(43200), w(-1)
	for name, c := range map[string]struct{ p, s, short, long *codexWindow }{
		"plus":            {five, week, five, week},
		"swapped":         {week, five, five, week},
		"free":            {month, nil, nil, month},
		"short only":      {five, nil, five, nil},
		"secondary only":  {nil, week, nil, week},
		"secondary short": {nil, five, five, nil},
		"none":            {nil, nil, nil, nil},
		"no percent":      {&codexWindow{}, week, nil, week},
	} {
		if short, long := codexWindows(c.p, c.s); short != c.short || long != c.long {
			t.Errorf("%s: %v %v", name, short, long)
		}
	}
	// Lengths unknown: primary is the short one.
	other := w(-1)
	if short, long := codexWindows(unknown, other); short != unknown || long != other {
		t.Errorf("no lengths: %v %v", short, long)
	}
}

func TestCodexRollout(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 4, 0, 30, 0, 0, time.Local)
	thread := "019a1b2c-3d4e-7f00-8a9b-0c1d2e3f4a5b"
	if got := CodexRollout(home, thread, now); got != "" {
		t.Fatalf("no file: %q", got)
	}
	// A conversation that started before midnight, and an old one resumed.
	y := filepath.Join(home, "sessions", "2026", "12", "03", "rollout-2026-12-03T23-50-00-"+thread+".jsonl")
	writeRollout(t, y, codexMeta)
	if got := CodexRollout(home, thread, now); got != y {
		t.Fatalf("yesterday: %q", got)
	}
	old := filepath.Join(home, "sessions", "2026", "10", "01", "rollout-2026-10-01T10-00-00-other.jsonl")
	writeRollout(t, old, codexMeta)
	if got := CodexRollout(home, "other", now); got != old {
		t.Fatalf("old: %q", got)
	}
	for _, bad := range []string{"", "*", "../x", "a/b"} {
		if got := CodexRollout(home, bad, now); got != "" {
			t.Errorf("%q: %q", bad, got)
		}
	}
	if got := CodexRollout("", thread, now); got != "" {
		t.Fatalf("no home: %q", got)
	}
}

// The newest rollout with limits, whatever its conversation; older than a
// week, or without limits, it is not used.
func TestCodexLatestUsage(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)
	day := func(d int, name string) string {
		return filepath.Join(home, "sessions", now.AddDate(0, 0, -d).Format("2006/01/02"), name)
	}
	if _, ok := CodexLatestUsage(home, now); ok {
		t.Fatal("usage from no files")
	}
	old := day(2, "rollout-a-old.jsonl")
	writeRollout(t, old, codexMeta, strings.Replace(codexTokens, "%s", "20", 1))
	newer := day(1, "rollout-b-new.jsonl")
	writeRollout(t, newer, codexMeta, strings.Replace(codexTokens, "%s", "30", 1))
	newest := day(0, "rollout-c-none.jsonl") // no limits (an API key)
	writeRollout(t, newest, codexMeta, codexNoRL)
	ages := map[string]time.Duration{old: 3 * time.Hour, newer: 2 * time.Hour, newest: time.Hour}
	for p, a := range ages {
		if err := os.Chtimes(p, now.Add(-a), now.Add(-a)); err != nil {
			t.Fatal(err)
		}
	}
	if u, ok := CodexLatestUsage(home, now); !ok || u.FiveHour == nil || u.FiveHour.UsedPct != 30 || u.Agent != AgentCodex {
		t.Fatalf("latest %+v %v", u, ok)
	}
	// Only files older than a week: nothing.
	home2 := t.TempDir()
	writeRollout(t, filepath.Join(home2, "sessions", now.AddDate(0, 0, -8).Format("2006/01/02"), "rollout-x.jsonl"), codexMeta, strings.Replace(codexTokens, "%s", "5", 1))
	if _, ok := CodexLatestUsage(home2, now); ok {
		t.Fatal("usage from a file older than a week")
	}
	if _, ok := CodexLatestUsage("", now); ok {
		t.Fatal("usage without a home")
	}
}
