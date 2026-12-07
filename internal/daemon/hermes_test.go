package daemon_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elionaz/panal/internal/notifycmd"
	"github.com/elionaz/panal/internal/protocol"
)

// Hermes' hook payloads, through `panal notify --from-hook hermes`: a turn,
// an approval it waits on, its context and model, its end; and the
// session id kept for a resume.
func TestHermesHooks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HERMES_HOME", home)
	fake := filepath.Join(t.TempDir(), "hermes")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	c, p, _ := startDaemon(t)
	writeProfiles(t, p.Profiles(), `
- id: fakehermes
  cmd: `+fake+`
  setup_hooks: hermes
`)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "fakehermes"})
	if err != nil {
		t.Fatal(err)
	}
	hook := func(payload string) {
		t.Helper()
		var out bytes.Buffer
		if err := notifycmd.Run([]string{"--session", s.ID, "--sock", p.Socket(), "--from-hook", "hermes"}, strings.NewReader(payload), &out, &out); err != nil {
			t.Fatalf("%s: %v %s", payload, err, out.String())
		}
		if out.Len() != 0 {
			// Hermes reads a hook's stdout as its answer.
			t.Fatalf("notify wrote %q", out.String())
		}
	}
	const sid = "20261205_101500_ab12cd"
	hermesStateDB(t, home, map[string]string{sid: s.Cwd})
	hook(`{"hook_event_name":"pre_llm_call","session_id":"` + sid + `","cwd":"/x","extra":{"model":"anthropic/claude-sonnet","is_first_turn":true}}`)
	if i := findSession(t, c, s.ID); i.State != "running" || i.Model != "anthropic/claude-sonnet" {
		t.Fatalf("after pre_llm_call %+v", i)
	}
	hook(`{"hook_event_name":"on_human_input_request","session_id":"` + sid + `","extra":{"kind":"approval","request_id":"r1","prompt":"rm -rf build"}}`)
	if i := findSession(t, c, s.ID); i.State != "waiting_input" || i.AttentionKind != "permission" || i.AttentionMessage != "rm -rf build" {
		t.Fatalf("after on_human_input_request %+v", i)
	}
	hook(`{"hook_event_name":"on_human_input_resolved","session_id":"` + sid + `","extra":{"kind":"approval","request_id":"r1","outcome":"approved"}}`)
	if i := findSession(t, c, s.ID); i.State != "running" {
		t.Fatalf("after on_human_input_resolved %+v", i)
	}
	hook(`{"hook_event_name":"post_api_request","session_id":"` + sid + `","extra":{"model":"anthropic/claude-sonnet","response_model":"claude-sonnet-5","context_length":200000,"usage":{"input_tokens":50000}}}`)
	i := findSession(t, c, s.ID)
	if i.Usage == nil || i.Usage.Agent != "hermes" || i.Usage.ContextPct == nil || *i.Usage.ContextPct != 25 || i.Usage.CostUSD != nil {
		t.Fatalf("usage %+v", i.Usage)
	}
	if i.Model != "claude-sonnet-5" || i.State != "running" {
		t.Fatalf("after post_api_request %+v", i)
	}
	hook(`{"hook_event_name":"on_session_end","session_id":"` + sid + `","extra":{"completed":true,"interrupted":false}}`)
	if i := findSession(t, c, s.ID); i.State != "idle" || i.AttentionKind != "done" {
		t.Fatalf("after on_session_end %+v", i)
	}
}

// hermes.connect / disconnect / status edit $HERMES_HOME/config.yaml with
// the daemon's executable.
func TestHermesConnectRPC(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HERMES_HOME", home)
	cfg := filepath.Join(home, "config.yaml")
	if err := os.WriteFile(cfg, []byte("model:\n  default: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _, _ := startDaemon(t)
	ctx := ctxT(t)
	st, err := c.Hermes(ctx, protocol.MethodHermesStatus)
	if err != nil || st.Connected || st.ConfigPath != cfg {
		t.Fatalf("status %+v %v", st, err)
	}
	if st, err = c.Hermes(ctx, protocol.MethodHermesConnect); err != nil || !st.Connected || !st.Current {
		t.Fatalf("connect %+v %v", st, err)
	}
	b, _ := os.ReadFile(cfg)
	if !strings.Contains(string(b), "notify --from-hook hermes") || !strings.Contains(string(b), "default: x") {
		t.Fatalf("config:\n%s", b)
	}
	if st, err = c.Hermes(ctx, protocol.MethodHermesDisconnect); err != nil || st.Connected {
		t.Fatalf("disconnect %+v %v", st, err)
	}
	if b, _ := os.ReadFile(cfg); string(b) != "model:\n  default: x\n" {
		t.Fatalf("after disconnect:\n%s", b)
	}
	if _, err := os.Stat(cfg + ".panal-backup"); err != nil {
		t.Fatal(err)
	}
}
