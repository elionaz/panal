package daemon_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/elionaz/panal/internal/notifycmd"
	"github.com/elionaz/panal/internal/paths"
	"github.com/elionaz/panal/internal/protocol"
)

func TestSuggestedCommands(t *testing.T) {
	c, p, _ := startDaemon(t)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	evc := eventStream(t, c, protocol.ClientUI)
	sess, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(protocol.EnvSession, sess.ID)
	t.Setenv(protocol.EnvSock, p.Socket())
	t.Setenv(paths.EnvHome, "")
	hook := func(payload string) {
		t.Helper()
		var out, errb bytes.Buffer
		if err := notifycmd.Run([]string{"--from-hook", "claude"}, strings.NewReader(payload), &out, &errb); err != nil {
			t.Fatalf("hook: err=%v stderr=%q", err, errb.String())
		}
	}
	want := []string{"git pull --ff-only\nscripts/tag-release.sh 1.17.0"}
	commandsEv := func(what string, want []string) {
		t.Helper()
		waitEvent(t, evc, what, func(e protocol.Event) bool {
			return e.SessionID == sess.ID && e.Type == protocol.EventSessionCommands && slices.Equal(e.Commands, want)
		})
	}

	// The end of a turn reports the shell blocks of its last message.
	hook(`{"session_id":"abc","cwd":"/x","hook_event_name":"UserPromptSubmit","prompt":"release"}`)
	hook(`{"session_id":"abc","cwd":"/x","hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"Merged. Tag it:\n\n` +
		"```\\ngit pull --ff-only\\nscripts/tag-release.sh 1.17.0\\n```\\n\\n```yaml\\nports:\\n  web: 3000\\n```" + `"}`)
	commandsEv("commands", want)
	if info := findSession(t, c, sess.ID); !slices.Equal(info.Commands, want) {
		t.Fatalf("session.list commands = %q", info.Commands)
	}

	// Working again without a turn start (codex reports only turn ends)
	// drops them too.
	if _, err := c.Notify(ctx, sess.ID, "running"); err != nil {
		t.Fatal(err)
	}
	commandsEv("cleared when running", nil)
	if info := findSession(t, c, sess.ID); info.Commands != nil {
		t.Fatalf("while running: %q", info.Commands)
	}
	if _, err := c.Notify(ctx, sess.ID, "idle"); err != nil {
		t.Fatal(err)
	}
	hook(`{"session_id":"abc","cwd":"/x","hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"` +
		"```\\ngit pull --ff-only\\nscripts/tag-release.sh 1.17.0\\n```" + `"}`)
	commandsEv("commands after idle", want)

	// Any client's commands get the hook's limits: five, none over 4 KiB.
	many := []string{"a", strings.Repeat("x", 5000), "b", "c", "d", "e", "f"}
	if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: sess.ID, State: "idle", Kind: "done", Commands: many}); err != nil {
		t.Fatal(err)
	}
	commandsEv("capped", []string{"a", "b", "c", "d", "e"})

	// A new turn drops them.
	hook(`{"session_id":"abc","cwd":"/x","hook_event_name":"UserPromptSubmit","prompt":"next"}`)
	commandsEv("cleared", nil)
	if info := findSession(t, c, sess.ID); info.Commands != nil {
		t.Fatalf("after a new turn: %q", info.Commands)
	}

	// A turn whose message has none leaves none; the exit clears them too.
	hook(`{"session_id":"abc","cwd":"/x","hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"` + "```bash\\nnpm run dev\\n```" + `"}`)
	commandsEv("commands again", []string{"npm run dev"})
	if _, err := c.Kill(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	commandsEv("cleared on exit", nil)
}

// A shell running a command reports busy (its input would go to the
// command, not the prompt); back at the prompt it doesn't.
func TestShellBusy(t *testing.T) {
	c, _, _ := startDaemon(t)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	sh, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.Attach(ctx, sh.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	go func() {
		for {
			if _, err := st.Recv(); err != nil {
				return
			}
		}
	}()
	busy := func() bool { return findSession(t, c, sh.ID).Busy }
	if err := st.Input([]byte("echo ready-$((40+2))\n")); err != nil {
		t.Fatal(err)
	}
	waitTail(t, c, sh.ID, "ready-42")
	waitFor(t, "idle shell", func() bool { return !busy() })
	if err := st.Input([]byte("sleep 30\n")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "busy shell", busy)
	if err := st.Input([]byte{0x03}); err != nil { // Ctrl-C
		t.Fatal(err)
	}
	waitFor(t, "idle again", func() bool { return !busy() })
	// Text typed without Enter is a draft; Enter (or Ctrl-C) ends it.
	if findSession(t, c, sh.ID).Draft {
		t.Fatal("draft after Ctrl-C")
	}
	if err := st.Input([]byte("echo half")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "draft", func() bool { return findSession(t, c, sh.ID).Draft })
	if err := st.Input([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "no draft", func() bool { return !findSession(t, c, sh.ID).Draft })
	// Agents never report busy.
	a, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	if findSession(t, c, a.ID).Busy {
		t.Fatal("agent busy")
	}
}

// In a heuristic session (codex's status), terminal output flips it to
// running without a new turn: a keystroke echoed or a redraw keeps the
// commands; a prompt the user submits (Enter) drops them.
func TestSuggestedCommandsHeuristic(t *testing.T) {
	c, _, _ := startDaemon(t)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	evc := eventStream(t, c, protocol.ClientUI)
	sess, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.Attach(ctx, sess.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	go func() {
		for {
			if _, err := st.Recv(); err != nil {
				return
			}
		}
	}()
	if err := st.Input([]byte("echo ready-$((40+2))\r")); err != nil {
		t.Fatal(err)
	}
	waitTail(t, c, sess.ID, "ready-42")
	waitFor(t, "idle", func() bool { return findSession(t, c, sess.ID).State == "idle" })

	want := []string{"npm test"}
	if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: sess.ID, State: "idle", Kind: "done", Commands: want}); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, evc, "commands", func(e protocol.Event) bool {
		return e.SessionID == sess.ID && e.Type == protocol.EventSessionCommands && slices.Equal(e.Commands, want)
	})
	// A keystroke echoed: running by output, then idle again.
	if err := st.Input([]byte("x")); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, evc, "running by output", func(e protocol.Event) bool {
		return e.SessionID == sess.ID && e.Type == protocol.EventSessionState && e.State == "running" && e.Source == "heuristic"
	})
	waitFor(t, "idle again", func() bool { return findSession(t, c, sess.ID).State == "idle" })
	if got := findSession(t, c, sess.ID).Commands; !slices.Equal(got, want) {
		t.Fatalf("after output: %q", got)
	}
	// Enter submits the line: a new turn.
	if err := st.Input([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, evc, "cleared by a submit", func(e protocol.Event) bool {
		return e.SessionID == sess.ID && e.Type == protocol.EventSessionCommands && e.Commands == nil
	})
}
