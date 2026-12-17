package daemon_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/protocol"
)

// With usage.context_guard: warn, a session whose context passes the
// threshold is warned once per crossing; an agent that can't be compacted
// is warned in compact mode too.
func TestContextGuardWarn(t *testing.T) {
	c, p, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	setGuard := func(mode string) {
		t.Helper()
		if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\nusage:\n  context_guard: "+mode+"\n  context_threshold: 70\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setGuard("warn")
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "guard")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	events := eventStream(t, c, "")
	report := func(agent string, pct float64) {
		t.Helper()
		if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: s.ID, Usage: &protocol.Usage{Agent: agent, ContextPct: &pct}}); err != nil {
			t.Fatal(err)
		}
	}
	guarded := func(what string) protocol.Event {
		t.Helper()
		return waitEvent(t, events, what, func(e protocol.Event) bool { return e.Type == protocol.EventSessionContext })
	}
	report("claude", 50)
	report("claude", 80)
	e := guarded("the warning")
	if e.SessionID != s.ID || e.Source != "warn" || !e.Raised || e.AttentionMessage != "Context at 80%: compact it (/compact) or go on in a new session" ||
		e.ProjectName != "guard" || e.Usage == nil || *e.Usage.ContextPct != 80 {
		t.Fatalf("warning %+v", e)
	}
	// Still above: no second warning; below, then above again: one more.
	report("claude", 85)
	report("claude", 40)
	report("claude", 90)
	if e := guarded("the second warning"); *e.Usage.ContextPct != 90 {
		t.Fatalf("second warning at %v", *e.Usage.ContextPct)
	}
	// Compact mode, an agent panal can't compact: warned.
	setGuard("compact")
	report("hermes", 30)
	report("hermes", 75)
	if e := guarded("the hermes warning"); e.Source != "warn" || *e.Usage.ContextPct != 75 {
		t.Fatalf("hermes %+v", e)
	}
	// Off: nothing.
	setGuard("off")
	report("claude", 10)
	report("claude", 99)
	setGuard("warn")
	report("claude", 10)
	report("claude", 71)
	if e := guarded("a warning after off"); *e.Usage.ContextPct != 71 {
		t.Fatalf("off warned at %v", *e.Usage.ContextPct)
	}
}

// compacts counts the /compact lines typed into a fake agent.
func (o *output) compacts() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return bytes.Count(o.buf.Bytes(), []byte("/compact Keep the task"))
}

func (o *output) waitCompacts(t *testing.T, n int, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for o.compacts() < n && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(400 * time.Millisecond) // anything extra shows up meanwhile
	if got := o.compacts(); got != n {
		t.Fatalf("%s: %d /compact, want %d\n%s", what, got, n, o.buf.String())
	}
}

// With usage.context_guard: compact, a Claude session above the threshold
// gets /compact once its turn ends: not while it works, not over a draft,
// once per crossing.
func TestContextGuardCompact(t *testing.T) {
	defer daemon.SetAutoTiming(100*time.Millisecond, 300*time.Millisecond, 200*time.Millisecond)()
	defer daemon.SetContextTiming(150*time.Millisecond, 200*time.Millisecond)()
	c, p, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\nmessages:\n  enabled: true\nusage:\n  context_guard: compact\n  context_threshold: 70\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := t.TempDir() + "/fakeclaude"
	if err := os.WriteFile(fake, []byte(fakeAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Profiles(), []byte(testProfiles+"- id: fakeclaude\n  cmd: "+fake+"\n  status: hooks\n  setup_hooks: claude\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.RescanProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "compact")
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "fakeclaude"})
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.Attach(ctx, b.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	replay := readUntil(t, st, func(_ []byte, f protocol.Frame) bool { return f.Type == protocol.FrameReplayDone })
	out := collect(t, st, replay)
	out.waitReady(t)
	notify := func(state string) {
		t.Helper()
		if _, err := c.Notify(ctx, b.ID, state); err != nil {
			t.Fatal(err)
		}
	}
	report := func(pct float64) {
		t.Helper()
		if _, err := c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: b.ID, Usage: &protocol.Usage{Agent: "claude", ContextPct: &pct}}); err != nil {
			t.Fatal(err)
		}
	}
	events := eventStream(t, c, "")
	// Above the threshold while it works: nothing yet.
	notify("running")
	report(80)
	out.waitCompacts(t, 0, "while running")
	// The turn ends: /compact.
	notify("idle")
	out.waitCompacts(t, 1, "turn end")
	e := waitEvent(t, events, "the compact event", func(e protocol.Event) bool { return e.Type == protocol.EventSessionContext })
	if e.SessionID != b.ID || e.Source != "compact" || e.Raised {
		t.Fatalf("event %+v", e)
	}
	// Still above at the next turn end: once per crossing.
	notify("running")
	report(85)
	notify("idle")
	out.waitCompacts(t, 1, "same crossing")
	// Compacted (below), then above again at its prompt, with a draft:
	// held until the draft is gone.
	report(20)
	if err := st.Input([]byte("half a prompt")); err != nil {
		t.Fatal(err)
	}
	report(75)
	time.Sleep(time.Second) // past the typing quiet time and a retry
	out.waitCompacts(t, 1, "draft")
	if err := st.Input([]byte{0x03}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); out.compacts() < 2 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	// A message right after /compact (within the quiet time): Deliver
	// says the session is busy, and the automatic delivery waits, then
	// still wakes it up.
	typed := time.Now()
	if _, err := c.MsgSend(ctx, protocol.MsgSendParams{To: b.ID, Body: "after compact"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.MsgDeliver(ctx, b.ID); err == nil && time.Since(typed) < 200*time.Millisecond {
		t.Fatal("Deliver right after /compact reported success")
	}
	out.waitNudges(t, 1, "message after /compact")
	out.waitCompacts(t, 2, "draft cleared")
}

// A Claude conversation that was compacted gets the session's recap at
// its SessionStart (its folder and branch); other starts don't.
func TestContextRecap(t *testing.T) {
	cli := panalCLI(t)
	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	repo := tempRepo(t)
	proj, err := c.ProjectAdd(ctx, repo, "recap")
	if err != nil {
		t.Fatal(err)
	}
	sh, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell", Mode: protocol.ModeWorktree, Branch: "feat/recap"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	// Its transcript: the first prompt, a message nudge, a compaction's
	// summary (a user line too) and the latest prompt.
	transcript := dir + "/t.jsonl"
	os.WriteFile(transcript, []byte(strings.Join([]string{
		`{"type":"user","message":{"role":"user","content":"fix the login bug"}}`,
		`{"type":"user","message":{"role":"user","content":"[panal] There are new messages for you from other sessions of this project."}}`,
		`{"type":"user","message":{"role":"user","content":"now add tests"}}`,
		`{"type":"user","isCompactSummary":true,"message":{"role":"user","content":"This session is being continued from a previous conversation..."}}`,
	}, "\n")), 0o600)
	hook := func(source string) string {
		t.Helper()
		in, outf := dir+"/"+source+".in", dir+"/"+source+".json"
		os.WriteFile(in, []byte(`{"hook_event_name":"SessionStart","source":"`+source+`","session_id":"abc-123","transcript_path":"`+transcript+`"}`), 0o600)
		runIn(t, c, sh.ID, cli+" notify --from-hook claude < "+in+" > "+outf+" 2>/dev/null")
		raw, _ := os.ReadFile(outf)
		var v struct {
			H struct {
				Ctx string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		_ = json.Unmarshal(raw, &v)
		return v.H.Ctx
	}
	if got := hook("startup"); strings.Contains(got, "compacted") { // also records the transcript
		t.Fatalf("startup got the recap:\n%s", got)
	}
	got := hook("compact")
	if !strings.Contains(got, "your conversation was just compacted") || !strings.Contains(got, "on branch feat/recap") ||
		!strings.Contains(got, sh.WorktreePath) || !strings.Contains(got, "a git worktree of your own") ||
		!strings.Contains(got, "as your user first asked it:\n  > fix the login bug") ||
		!strings.Contains(got, "latest prompt:\n  > now add tests") ||
		strings.Contains(got, "There are new messages") || strings.Contains(got, "continued from a previous") {
		t.Fatalf("recap:\n%s", got)
	}
}

func TestRecapReview(t *testing.T) {
	r := protocol.Review{Number: 7, URL: "https://x/pull/7", Round: 2, Author: "a", Reviewer: "r", State: protocol.ReviewChanges,
		Findings: []string{"one\nline", "2", "3", "4", "5", "6", "7"}}
	got := daemon.RecapReview(r, "a")
	if !strings.HasPrefix(got, "- Your work is pull request #7 (https://x/pull/7); panal's reviewer asked for changes (round 2):\n  - one line\n") ||
		!strings.HasSuffix(got, "\n  - 5\n  - …and 2 more") {
		t.Fatalf("changes:\n%s", got)
	}
	if got := daemon.RecapReview(r, "r"); got != "- You are panal's reviewer of pull request #7 (https://x/pull/7), round 2." {
		t.Fatalf("reviewer: %s", got)
	}
	r.State = protocol.ReviewApproved
	if got := daemon.RecapReview(r, "a"); !strings.Contains(got, "approved it (round 2)") {
		t.Fatalf("approved: %s", got)
	}
}
