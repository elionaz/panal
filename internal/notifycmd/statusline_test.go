package notifycmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/hooks"
)

// A status line payload as Claude Code sends it (trimmed).
const statusSample = `{"hook_event_name":"Status","session_id":"abc","cwd":"/nowhere","model":{"id":"claude-opus-5-5"},
"workspace":{"current_dir":"/nowhere","project_dir":"%s"},
"cost":{"total_cost_usd":1.5,"total_duration_ms":1000},
"context_window":{"used_percentage":42,"context_window_size":200000},
"rate_limits":{"five_hour":{"used_percentage":63.5,"resets_at":1796493600},"seven_day":{"used_percentage":21}}}`

func TestStatusLineUsage(t *testing.T) {
	u, ok := statusLineUsage([]byte(strings.Replace(statusSample, "%s", "/p", 1)))
	if !ok || u.Agent != hooks.AgentClaude || u.CostUSD == nil || *u.CostUSD != 1.5 || u.ContextPct == nil || *u.ContextPct != 42 {
		t.Fatalf("usage %+v %v", u, ok)
	}
	if u.FiveHour == nil || u.FiveHour.UsedPct != 63.5 || !u.FiveHour.ResetsAt.Equal(time.Unix(1796493600, 0)) {
		t.Fatalf("five hour %+v", u.FiveHour)
	}
	if u.Weekly == nil || u.Weekly.UsedPct != 21 || !u.Weekly.ResetsAt.IsZero() {
		t.Fatalf("weekly %+v", u.Weekly)
	}
	// Early in a session (API key users have no rate_limits): what there is.
	u, ok = statusLineUsage([]byte(`{"cost":{"total_cost_usd":0},"context_window":{"used_percentage":null},"rate_limits":{"five_hour":{"used_percentage":null}}}`))
	if !ok || u.CostUSD == nil || u.ContextPct != nil || u.FiveHour != nil || u.Weekly != nil {
		t.Fatalf("early %+v %v", u, ok)
	}
	for _, bad := range []string{`{}`, `not json`, `{"context_window":{}}`} {
		if _, ok := statusLineUsage([]byte(bad)); ok {
			t.Errorf("%s: usage found", bad)
		}
	}
}

func TestStatusLineRunsTheUsersOwn(t *testing.T) {
	conf, proj := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", conf)
	t.Setenv(hooks.EnvStatusLineChained, "")
	got := filepath.Join(t.TempDir(), "stdin")
	hud := `cat > '` + got + `'; printf 'my hud %s' "$` + hooks.EnvStatusLineChained + `"; echo oops >&2`
	writeSettings := func(path, command string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(path), 0o700)
		b := `{"statusLine":{"type":"command","command":` + strconvQuote(command) + `}}`
		if err := os.WriteFile(path, []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeSettings(filepath.Join(conf, "settings.json"), "echo user-level")
	writeSettings(filepath.Join(proj, ".claude", "settings.json"), hud)
	payload := strings.Replace(statusSample, "%s", proj, 1)

	var out, errOut bytes.Buffer
	// No session (not run by panal): it still shows the user's status line.
	if err := Run([]string{"--session", "", "--sock", filepath.Join(t.TempDir(), "none.sock"), "--statusline"},
		strings.NewReader(payload), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if out.String() != "my hud 1" || errOut.String() != "oops\n" {
		t.Fatalf("stdout %q stderr %q", out.String(), errOut.String())
	}
	if b, _ := os.ReadFile(got); string(b) != payload {
		t.Fatalf("the user's status line got %q", b)
	}

	// A daemon that isn't there doesn't block it for long, nor fail it.
	out.Reset()
	start := time.Now()
	if err := Run([]string{"--session", "s1", "--sock", filepath.Join(t.TempDir(), "none.sock"), "--statusline"},
		strings.NewReader(payload), &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if out.String() != "my hud 1" || time.Since(start) > 3*time.Second {
		t.Fatalf("stdout %q after %v", out.String(), time.Since(start))
	}

	// Called again from the user's status line: nothing, no loop.
	t.Setenv(hooks.EnvStatusLineChained, "1")
	out.Reset()
	if err := Run([]string{"--statusline"}, strings.NewReader(payload), &out, &errOut); err != nil || out.Len() != 0 {
		t.Fatalf("chained: %q %v", out.String(), err)
	}
}

func TestStatusLineWithoutUsersOwn(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv(hooks.EnvStatusLineChained, "")
	var out bytes.Buffer
	payload := strings.Replace(statusSample, "%s", t.TempDir(), 1)
	if err := Run([]string{"--session", "", "--statusline"}, strings.NewReader(payload), &out, &out); err != nil || out.Len() != 0 {
		t.Fatalf("no status line of the user's: %q %v", out.String(), err)
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
