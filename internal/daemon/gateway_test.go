package daemon_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/notifycmd"
	"github.com/elionaz/panal/internal/protocol"
)

// A process outside a session's process tree (a tool Hermes runs in its
// shared gateway) sends as that session with its PANAL_SESSION_PROOF;
// without it, or with a wrong one, it is the user.
func TestSessionProofNamesSender(t *testing.T) {
	c, p, _ := startDaemon(t)
	writeProfiles(t, p.Profiles(), `
- id: proof
  cmd: /bin/sh
  args: ["-c", "echo \"P=$PANAL_SESSION_PROOF.\"; exec sleep 30"]
`)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	a, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "proof"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	var proof string
	waitFor(t, "proof printed", func() bool {
		lines, _ := c.Tail(ctx, a.ID, 20)
		for _, l := range lines {
			if v, ok := strings.CutPrefix(strings.TrimSpace(l), "P="); ok && len(v) > 1 {
				proof = strings.TrimSuffix(v, ".")
				return true
			}
		}
		return false
	})
	if len(proof) != 64 {
		t.Fatalf("proof %q", proof)
	}
	send := func(session, proof, body string) string {
		t.Helper()
		t.Setenv(protocol.EnvSession, session)
		t.Setenv(protocol.EnvProof, proof)
		l, err := client.New(p.Socket()).MsgSend(ctx, protocol.MsgSendParams{To: b.ID, Body: body, ProjectID: proj.ID})
		if err != nil || len(l) != 1 {
			t.Fatalf("send %q: %v %v", body, l, err)
		}
		return l[0].From
	}
	if from := send(a.ID, proof, "proven"); from != a.ID {
		t.Fatalf("with the proof: from %q", from)
	}
	if from := send(a.ID, strings.Repeat("0", 64), "forged"); from != "user" {
		t.Fatalf("wrong proof: from %q", from)
	}
	if from := send(b.ID, proof, "other session's proof"); from != "user" {
		t.Fatalf("a's proof for b: from %q", from)
	}
	if from := send(a.ID, "", "no proof"); from != "user" {
		t.Fatalf("no proof: from %q", from)
	}
}

// hermesStateDB writes a Hermes state.db with sessions id -> cwd, with
// the sqlite3 command (skipping the test without it).
func hermesStateDB(t *testing.T, home string, rows map[string]string) {
	t.Helper()
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("no sqlite3 command")
	}
	sql := "CREATE TABLE IF NOT EXISTS sessions (id TEXT PRIMARY KEY, cwd TEXT); DELETE FROM sessions;"
	for id, cwd := range rows {
		sql += "INSERT INTO sessions VALUES ('" + id + "', '" + cwd + "');"
	}
	if out, err := exec.Command(bin, filepath.Join(home, "state.db"), sql).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v %s", err, out)
	}
}

// Hermes' hooks run in a gateway shared by its sessions, with whatever
// PANAL_SESSION started it: the daemon routes them by Hermes' session id,
// through the folder Hermes recorded for it, then by the id it learned.
func TestHermesHooksRouteBySession(t *testing.T) {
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
	dirA, dirB := t.TempDir(), t.TempDir()
	proj, err := c.ProjectAdd(ctx, dirA, "")
	if err != nil {
		t.Fatal(err)
	}
	a, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "fakehermes"})
	if err != nil {
		t.Fatal(err)
	}
	projB, err := c.ProjectAdd(ctx, dirB, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: projB.ID, ProfileID: "fakehermes"})
	if err != nil {
		t.Fatal(err)
	}
	const sidA, sidB, foreign = "local-aaaa", "local-bbbb", "local-ffff"
	hermesStateDB(t, home, map[string]string{sidA: a.Cwd, sidB: b.Cwd, foreign: t.TempDir()})
	// The gateway was started by session a: its PANAL_SESSION is a's.
	hook := func(payload string) {
		t.Helper()
		var out bytes.Buffer
		if err := notifycmd.Run([]string{"--session", a.ID, "--sock", p.Socket(), "--from-hook", "hermes"}, strings.NewReader(payload), &out, &out); err != nil {
			t.Fatalf("%s: %v %s", payload, err, out.String())
		}
		if out.Len() != 0 {
			t.Fatalf("notify wrote %q", out.String())
		}
	}
	hook(`{"hook_event_name":"pre_llm_call","session_id":"` + sidB + `","extra":{"model":"model-b"}}`)
	if i := findSession(t, c, b.ID); i.State != "running" || i.Model != "model-b" {
		t.Fatalf("b after its pre_llm_call %+v", i)
	}
	if i := findSession(t, c, a.ID); i.Model != "" {
		t.Fatalf("b's event reached a: %+v", i)
	}
	hook(`{"hook_event_name":"pre_llm_call","session_id":"` + sidA + `","extra":{"model":"model-a"}}`)
	if i := findSession(t, c, a.ID); i.Model != "model-a" {
		t.Fatalf("a after its pre_llm_call %+v", i)
	}
	// A Hermes session outside panal: dropped, no error.
	hook(`{"hook_event_name":"pre_llm_call","session_id":"` + foreign + `","extra":{"model":"model-x"}}`)
	if a2, b2 := findSession(t, c, a.ID), findSession(t, c, b.ID); a2.Model != "model-a" || b2.Model != "model-b" {
		t.Fatalf("foreign event landed: %q %q", a2.Model, b2.Model)
	}
	// Learned: b's id routes without its row.
	hermesStateDB(t, home, map[string]string{})
	hook(`{"hook_event_name":"on_human_input_request","session_id":"` + sidB + `","extra":{"kind":"approval","prompt":"rm -rf build"}}`)
	if i := findSession(t, c, b.ID); i.State != "waiting_input" || i.AttentionMessage != "rm -rf build" {
		t.Fatalf("b after its approval %+v", i)
	}
	if i := findSession(t, c, a.ID); i.State == "waiting_input" {
		t.Fatalf("b's approval reached a: %+v", i)
	}
}
