package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeJSON(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeSettingsStatusLine(t *testing.T) {
	var cfg struct {
		StatusLine *struct {
			Type            string `json:"type"`
			Command         string `json:"command"`
			Padding         *int   `json:"padding"`
			RefreshInterval *int   `json:"refreshInterval"`
		} `json:"statusLine"`
	}
	if err := json.Unmarshal(ClaudeSettings("/x/panal", "/s.sock", nil), &cfg); err != nil || cfg.StatusLine != nil {
		t.Fatalf("status line without asking: %+v %v", cfg.StatusLine, err)
	}
	two, ten := 2, 10
	if err := json.Unmarshal(ClaudeSettings("/x/my panal", "/s.sock", &StatusLine{Padding: &two, RefreshInterval: &ten}), &cfg); err != nil {
		t.Fatal(err)
	}
	sl := cfg.StatusLine
	if sl == nil || sl.Type != "command" || sl.Command != `'/x/my panal' notify --sock /s.sock --statusline` ||
		sl.Padding == nil || *sl.Padding != 2 || sl.RefreshInterval == nil || *sl.RefreshInterval != 10 {
		t.Fatalf("status line %+v", sl)
	}
}

func TestSetupStatusLineCarriesUserOptions(t *testing.T) {
	conf := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", conf)
	writeJSON(t, filepath.Join(conf, "settings.json"), `{"statusLine":{"type":"command","command":"my-hud","padding":1}}`)
	dir := t.TempDir()
	read := func(opts ...Option) map[string]json.RawMessage {
		t.Helper()
		inj, err := Setup(AgentClaude, dir, "/x/panal", "/s.sock", opts...)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(inj.Args[1])
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := read(); m["statusLine"] != nil {
		t.Fatalf("status line without WithStatusLine: %s", m["statusLine"])
	}
	m := read(WithStatusLine(true))
	var sl struct {
		Command string `json:"command"`
		Padding *int   `json:"padding"`
	}
	if err := json.Unmarshal(m["statusLine"], &sl); err != nil || sl.Padding == nil || *sl.Padding != 1 ||
		sl.Command != "/x/panal notify --sock /s.sock --statusline" {
		t.Fatalf("status line %s %v", m["statusLine"], err)
	}
	// Turned off again: gone.
	if m := read(WithStatusLine(false)); m["statusLine"] != nil {
		t.Fatalf("status line after turning it off: %s", m["statusLine"])
	}
}

func TestUserStatusLineCommand(t *testing.T) {
	conf, proj := t.TempDir(), t.TempDir()
	if got := UserStatusLineCommand(proj, conf); got != "" {
		t.Fatalf("none set: %q", got)
	}
	writeJSON(t, filepath.Join(conf, "settings.json"), `{"statusLine":{"type":"command","command":" user-hud "}}`)
	if got := UserStatusLineCommand(proj, conf); got != "user-hud" {
		t.Fatalf("user: %q", got)
	}
	writeJSON(t, filepath.Join(proj, ".claude", "settings.json"), `{"statusLine":{"type":"command","command":"project-hud"}}`)
	if got := UserStatusLineCommand(proj, conf); got != "project-hud" {
		t.Fatalf("project over user: %q", got)
	}
	writeJSON(t, filepath.Join(proj, ".claude", "settings.local.json"), `{"statusLine":{"type":"command","command":"local-hud"}}`)
	if got := UserStatusLineCommand(proj, conf); got != "local-hud" {
		t.Fatalf("local over project: %q", got)
	}
	// A file without a status line (or broken) doesn't hide the next one.
	writeJSON(t, filepath.Join(proj, ".claude", "settings.local.json"), `{"model":"x"}`)
	writeJSON(t, filepath.Join(proj, ".claude", "settings.json"), `not json`)
	if got := UserStatusLineCommand(proj, conf); got != "user-hud" {
		t.Fatalf("falls through to user: %q", got)
	}
	writeJSON(t, filepath.Join(conf, "settings.json"), `{"statusLine":{"type":"other","command":"x"}}`)
	if got := UserStatusLineCommand("", conf); got != "" {
		t.Fatalf("non-command type: %q", got)
	}
}
