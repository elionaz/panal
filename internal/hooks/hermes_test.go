package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/elionaz/panal/internal/status"
)

const userHermesConfig = `# my Hermes settings
model:
  default: anthropic/claude-sonnet # the usual one
hooks:
  pre_tool_call:
    - matcher: terminal
      command: ~/.hermes/agent-hooks/guard.sh # mine
      timeout: 10
  post_tool_call:
    - command: ~/.hermes/agent-hooks/fmt.sh
`

func hermesFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if content != "" {
		if err := os.WriteFile(p, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

// hermesHooks is the config's hooks: event -> commands.
func hermesHooks(t *testing.T, path string) map[string][]string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Hooks map[string][]struct {
			Command string `yaml:"command"`
			Timeout int    `yaml:"timeout"`
		} `yaml:"hooks"`
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	out := map[string][]string{}
	for ev, list := range cfg.Hooks {
		for _, e := range list {
			out[ev] = append(out[ev], e.Command)
		}
	}
	return out
}

func TestConnectHermesKeepsUserConfig(t *testing.T) {
	p := hermesFile(t, userHermesConfig)
	exe := "/Applications/panal.app/Contents/MacOS/panal"
	if err := ConnectHermes(p, exe); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	for _, keep := range []string{"# my Hermes settings", "# the usual one", "# mine", "matcher: terminal", "timeout: 10"} {
		if !strings.Contains(string(b), keep) {
			t.Errorf("lost %q:\n%s", keep, b)
		}
	}
	h := hermesHooks(t, p)
	cmd := HermesHookCommand(exe)
	for _, ev := range hermesEvents {
		if l := h[ev]; len(l) == 0 || l[len(l)-1] != cmd {
			t.Errorf("%s: %v", ev, l)
		}
	}
	if l := h["pre_tool_call"]; len(l) != 2 || l[0] != "~/.hermes/agent-hooks/guard.sh" {
		t.Errorf("pre_tool_call %v", l)
	}
	if l := h["post_tool_call"]; len(l) != 1 {
		t.Errorf("post_tool_call %v", l)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", st.Mode())
	}
	backup, err := os.ReadFile(p + ".panal-backup")
	if err != nil || string(backup) != userHermesConfig {
		t.Fatalf("backup %q %v", backup, err)
	}
	if st, err := HermesStatus(p, exe); err != nil || !st.Connected || !st.Current {
		t.Fatalf("status %+v %v", st, err)
	}

	// Again: nothing changes.
	before, _ := os.ReadFile(p)
	if err := ConnectHermes(p, exe); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(p); string(after) != string(before) {
		t.Fatalf("second connect changed the file:\n%s", after)
	}

	// Another executable: out of date until connected again, which
	// replaces panal's entries.
	moved := "/Users/me/Applications/panal app/panal"
	if st, _ := HermesStatus(p, moved); !st.Connected || st.Current {
		t.Fatalf("status for another exe %+v", st)
	}
	if err := ConnectHermes(p, moved); err != nil {
		t.Fatal(err)
	}
	h = hermesHooks(t, p)
	if l := h["pre_tool_call"]; len(l) != 2 || l[1] != HermesHookCommand(moved) {
		t.Fatalf("reconnected pre_tool_call %v", l)
	}
	if b, _ := os.ReadFile(p + ".panal-backup"); string(b) != userHermesConfig {
		t.Fatal("backup overwritten")
	}

	if err := DisconnectHermes(p); err != nil {
		t.Fatal(err)
	}
	h = hermesHooks(t, p)
	if len(h) != 2 || len(h["pre_tool_call"]) != 1 || len(h["post_tool_call"]) != 1 {
		t.Fatalf("after disconnect %v", h)
	}
	b, _ = os.ReadFile(p)
	if !strings.Contains(string(b), "# mine") {
		t.Fatalf("disconnect lost comments:\n%s", b)
	}
	if st, _ := HermesStatus(p, moved); st.Connected {
		t.Fatalf("still connected %+v", st)
	}
}

func TestConnectHermesNewFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "home", "config.yaml")
	if err := ConnectHermes(p, "/usr/local/bin/panal"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p + ".panal-backup"); err == nil {
		t.Fatal("backup of a file that did not exist")
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	if len(hermesHooks(t, p)) != len(hermesEvents) {
		t.Fatal("events missing")
	}
	// Disconnecting leaves no hooks: key.
	if err := DisconnectHermes(p); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "hooks") {
		t.Fatalf("left %q", b)
	}
}

func TestConnectHermesEdgeConfigs(t *testing.T) {
	for name, content := range map[string]string{
		"null hooks":  "model: x\nhooks:\n",
		"empty event": "hooks:\n  pre_llm_call:\n",
		"empty file":  "\n",
	} {
		p := hermesFile(t, content)
		if err := ConnectHermes(p, "/bin/panal"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if st, err := HermesStatus(p, "/bin/panal"); err != nil || !st.Current {
			t.Fatalf("%s: %+v %v", name, st, err)
		}
	}
	for name, content := range map[string]string{
		"hooks list": "hooks: [a]\n",
		"not a map":  "- a\n",
		"bad yaml":   "hooks: [\n",
	} {
		p := hermesFile(t, content)
		if err := ConnectHermes(p, "/bin/panal"); err == nil {
			t.Fatalf("%s: no error", name)
		}
		if b, _ := os.ReadFile(p); string(b) != content {
			t.Fatalf("%s: file changed", name)
		}
	}
	// Disconnecting a missing file creates nothing.
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := DisconnectHermes(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("disconnect created the file")
	}
}

func TestHermesHookCommandQuotes(t *testing.T) {
	if got := HermesHookCommand("/Applications/panal.app/Contents/MacOS/panal"); got != "/Applications/panal.app/Contents/MacOS/panal notify --from-hook hermes" {
		t.Fatal(got)
	}
	if got := HermesHookCommand("/Users/me/My Apps/panal"); got != "'/Users/me/My Apps/panal' notify --from-hook hermes" {
		t.Fatal(got)
	}
}

func TestParseHermes(t *testing.T) {
	cases := []struct {
		payload string
		state   status.State
		kind    status.Kind
		msg     string
		act     string
	}{
		{`{"hook_event_name":"pre_llm_call","session_id":"s","extra":{"model":"m","is_first_turn":true}}`, status.Running, "", "", "Thinking…"},
		{`{"hook_event_name":"pre_tool_call","tool_name":"terminal","tool_input":{"command":"go test ./..."},"session_id":"s"}`, status.Running, "", "", "Bash: go test ./..."},
		{`{"hook_event_name":"pre_tool_call","tool_name":"read_file","tool_input":{"path":"/r/main.go"},"session_id":"s"}`, status.Running, "", "", "Reading main.go"},
		{`{"hook_event_name":"on_human_input_request","session_id":"s","extra":{"kind":"approval","prompt":"rm -rf\nbuild"}}`, status.WaitingInput, status.KindPermission, "rm -rf build", ""},
		{`{"hook_event_name":"on_human_input_request","session_id":"s","extra":{"kind":"clarify","prompt":"Which DB?"}}`, status.WaitingInput, status.KindQuestion, "Which DB?", ""},
		{`{"hook_event_name":"on_human_input_resolved","session_id":"s","extra":{"kind":"approval","outcome":"approved"}}`, status.Running, "", "", ""},
		{`{"hook_event_name":"on_session_end","session_id":"s","extra":{"completed":true,"interrupted":false}}`, status.Idle, status.KindDone, "", ""},
		{`{"hook_event_name":"on_session_end","session_id":"s","extra":{"completed":false,"interrupted":true}}`, status.Idle, status.KindDone, "Interrupted", ""},
		{`{"hook_event_name":"on_session_end","session_id":"s","extra":{"completed":false,"failed":true,"turn_exit_reason":"api_error"}}`, status.Idle, status.KindError, "api_error", ""},
	}
	for _, c := range cases {
		ev, ok, err := Parse(AgentHermes, []byte(c.payload))
		if err != nil || !ok {
			t.Fatalf("%s: ok=%v err=%v", c.payload, ok, err)
		}
		if ev.State != c.state || ev.Kind != c.kind || ev.Message != c.msg || ev.Activity != c.act {
			t.Errorf("%s:\n got %+v", c.payload, ev)
		}
	}
	if _, ok, err := Parse(AgentHermes, []byte(`{"hook_event_name":"post_api_request"}`)); ok || err != nil {
		t.Fatal("post_api_request is not a state")
	}
	if _, _, err := Parse(AgentHermes, []byte(`nope`)); err == nil {
		t.Fatal("bad payload")
	}
}

func TestHermesRefModelContext(t *testing.T) {
	api := []byte(`{"hook_event_name":"post_api_request","session_id":"20261205_101500_ab12","extra":{"model":"anthropic/claude-sonnet","response_model":"claude-sonnet-5","context_length":200000,"usage":{"input_tokens":50000,"output_tokens":900}}}`)
	if id, _ := SessionRef(AgentHermes, api); id != "20261205_101500_ab12" {
		t.Fatalf("ref %q", id)
	}
	if m := Model(AgentHermes, api); m != "claude-sonnet-5" {
		t.Fatalf("model %q", m)
	}
	if m := Model(AgentHermes, []byte(`{"hook_event_name":"pre_llm_call","extra":{"model":"openai/gpt-5"}}`)); m != "openai/gpt-5" {
		t.Fatalf("model %q", m)
	}
	if m := Model(AgentHermes, []byte(`{"hook_event_name":"pre_tool_call","extra":{"model":"x"}}`)); m != "" {
		t.Fatalf("model from pre_tool_call %q", m)
	}
	if pct, ok := HermesContext(api); !ok || pct != 25 {
		t.Fatalf("context %v %v", pct, ok)
	}
	for _, p := range []string{
		`{"hook_event_name":"post_api_request","extra":{"usage":{"input_tokens":5}}}`,
		`{"hook_event_name":"pre_llm_call","extra":{"context_length":10,"usage":{"input_tokens":5}}}`,
	} {
		if _, ok := HermesContext([]byte(p)); ok {
			t.Fatalf("context from %s", p)
		}
	}
	if pct, _ := HermesContext([]byte(`{"hook_event_name":"post_api_request","extra":{"context_length":10,"usage":{"input_tokens":50}}}`)); pct != 100 {
		t.Fatalf("capped %v", pct)
	}
}
