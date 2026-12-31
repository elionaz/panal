package daemon_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/paths"
	"github.com/elionaz/panal/internal/protocol"
)

// launchProfiles adds an agent without a first-prompt argument (cat: the
// typed line shows in its output) to the test profiles.
const launchProfiles = testProfiles + `
- id: catagent
  cmd: /bin/cat
  idle_seconds: 0.2
`

// botDaemon runs a daemon whose next connection that asks for more than
// reading comes from Grok Bot once armed is set (it is cleared then).
func botDaemon(t *testing.T, origin func(net.Conn) string) (*client.Client, paths.Paths) {
	t.Helper()
	c, p, _ := botDaemonSrv(t, origin)
	return c, p
}

func botDaemonSrv(t *testing.T, origin func(net.Conn) string) (*client.Client, paths.Paths, *daemon.Server) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "agt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	p := paths.In(dir)
	if err := os.WriteFile(p.Profiles(), []byte(launchProfiles), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := daemon.New(daemon.Config{
		Paths: p, IdleAfter: time.Hour, KillGrace: time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Exe: "/opt/panal test/panal",
		Notifier: func(daemon.Notification) {}, SearchPath: hermeticPath, OriginOf: origin,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Errorf("daemon did not stop; panal goroutines:\n%s", panalStacks())
		}
	})
	c := client.New(p.Socket())
	waitFor(t, "daemon up", func() bool { return c.Ping(context.Background()) == nil })
	return c, p, srv
}

// armedBot: the next connection that is checked is Grok Bot's.
func armedBot() (*atomic.Bool, func(net.Conn) string) {
	var armed atomic.Bool
	return &armed, func(net.Conn) string {
		if armed.CompareAndSwap(true, false) {
			return protocol.OriginGrokBot
		}
		return ""
	}
}

type spawnResult struct {
	info protocol.SessionInfo
	err  error
}

// botSpawn asks for p as Grok Bot and waits until the launch is pending.
func botSpawn(t *testing.T, c *client.Client, armed *atomic.Bool, p protocol.SpawnParams) <-chan spawnResult {
	t.Helper()
	armed.Store(true)
	out := make(chan spawnResult, 1)
	go func() {
		info, err := c.Spawn(context.Background(), p)
		out <- spawnResult{info, err}
	}()
	waitFor(t, "the bot's connection checked", func() bool { return !armed.Load() })
	waitFor(t, "the launch pending", func() bool {
		ls, err := c.Launches(context.Background())
		return err == nil && len(ls) == 1
	})
	return out
}

func recv(t *testing.T, ch <-chan spawnResult) spawnResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("the bot's spawn did not return")
	}
	return spawnResult{}
}

func TestBotLaunchApproved(t *testing.T) {
	armed, origin := armedBot()
	c, _ := botDaemon(t, origin)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "app")
	if err != nil {
		t.Fatal(err)
	}
	const task = "Fix the login form and run the tests"
	ch := botSpawn(t, c, armed, protocol.SpawnParams{ProjectID: "app", ProfileID: "hookedclaude", Prompt: task, TrustSetup: true})
	ls, _ := c.Launches(ctx)
	l := ls[0]
	if l.Origin != protocol.OriginGrokBot || l.ProjectID != proj.ID || l.ProjectName != "app" || l.ProfileID != "hookedclaude" ||
		l.Prompt != task || !l.Expires.After(l.At) {
		t.Fatalf("launch = %+v", l)
	}
	if ss, _ := c.Sessions(ctx); len(ss) != 0 {
		t.Fatalf("started before the user approved: %+v", ss)
	}
	if err := c.LaunchDecide(ctx, l.ID, true); err != nil {
		t.Fatal(err)
	}
	r := recv(t, ch)
	if r.err != nil {
		t.Fatal(r.err)
	}
	// Claude Code takes the task as its first prompt.
	if r.info.Origin != protocol.OriginGrokBot || len(r.info.Args) == 0 || r.info.Args[len(r.info.Args)-1] != task {
		t.Fatalf("session = %+v", r.info)
	}
	if s := findSession(t, c, r.info.ID); s.Origin != protocol.OriginGrokBot {
		t.Fatalf("listed origin = %q", s.Origin)
	}
	if ls, _ := c.Launches(ctx); len(ls) != 0 {
		t.Fatalf("answered launch still pending: %+v", ls)
	}
	if err := c.LaunchDecide(ctx, l.ID, true); err == nil {
		t.Fatal("a launch was answered twice")
	}
}

func TestBotLaunchRejectedOrExpired(t *testing.T) {
	armed, origin := armedBot()
	c, _ := botDaemon(t, origin)
	ctx := ctxT(t)
	if _, err := c.ProjectAdd(ctx, t.TempDir(), "app"); err != nil {
		t.Fatal(err)
	}
	ch := botSpawn(t, c, armed, protocol.SpawnParams{ProjectID: "app", ProfileID: "hookedclaude", Prompt: "x"})
	ls, _ := c.Launches(ctx)
	if err := c.LaunchDecide(ctx, ls[0].ID, false); err != nil {
		t.Fatal(err)
	}
	if r := recv(t, ch); r.err == nil {
		t.Fatalf("rejected launch started %+v", r.info)
	} else if code, _, _ := apierr.Code(r.err); code != apierr.LaunchRejected {
		t.Fatalf("rejected: %v (code %q)", r.err, code)
	}

	defer daemon.SetLaunchWait(300 * time.Millisecond)()
	ch = botSpawn(t, c, armed, protocol.SpawnParams{ProjectID: "app", ProfileID: "hookedclaude", Prompt: "x"})
	if r := recv(t, ch); r.err == nil {
		t.Fatalf("expired launch started %+v", r.info)
	} else if code, _, _ := apierr.Code(r.err); code != apierr.LaunchExpired {
		t.Fatalf("expired: %v (code %q)", r.err, code)
	}
	if ss, _ := c.Sessions(ctx); len(ss) != 0 {
		t.Fatalf("sessions after no launch was approved: %+v", ss)
	}
	waitFor(t, "no launch pending", func() bool {
		ls, err := c.Launches(ctx)
		return err == nil && len(ls) == 0
	})
}

func TestBotOnlyReads(t *testing.T) {
	armed, origin := armedBot()
	c, _ := botDaemon(t, origin)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "app")
	if err != nil {
		t.Fatal(err)
	}
	sh, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell"})
	if err != nil {
		t.Fatal(err)
	}

	// Reading is open (the connection is not even checked).
	armed.Store(true)
	if _, err := c.Sessions(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ProjectList(ctx); err != nil {
		t.Fatal(err)
	}
	if !armed.Load() {
		t.Fatal("a read was checked for its origin")
	}
	forbidden := func(what string, call func() error) {
		t.Helper()
		armed.Store(true)
		err := call()
		if code, _, _ := apierr.Code(err); code != apierr.BotForbidden {
			t.Fatalf("%s from Grok Bot: %v (code %q)", what, err, code)
		}
	}
	forbidden("kill", func() error { _, err := c.Kill(ctx, sh.ID); return err })
	forbidden("project remove", func() error { return c.ProjectRemove(ctx, proj.ID) })
	forbidden("launch approve", func() error { return c.LaunchDecide(ctx, "x", true) })
	forbidden("launch list", func() error { _, err := c.Launches(ctx); return err })
	forbidden("message", func() error {
		_, err := c.MsgSend(ctx, protocol.MsgSendParams{To: sh.ID, Body: "hi", ProjectID: proj.ID})
		return err
	})
	forbidden("shell", func() error {
		_, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell", Prompt: "ls"})
		return err
	})
	armed.Store(true)
	if _, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "hookedclaude"}); err == nil || !strings.Contains(err.Error(), "--prompt") {
		t.Fatalf("a launch without a task: %v", err)
	}
	if s := findSession(t, c, sh.ID); s.State == "exited" {
		t.Fatal("the bot closed a session")
	}
	if ls, _ := c.Launches(ctx); len(ls) != 0 {
		t.Fatalf("pending: %+v", ls)
	}
}

// The user's own spawn with a task: an agent without a first-prompt
// argument is told where the task is once it waits for input.
func TestSpawnPrompt(t *testing.T) {
	c, _ := botDaemon(t, nil)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "app")
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "catagent", Prompt: "Write the docs", Cols: 220, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	if info.Origin != "" || slices.Contains(info.Args, "Write the docs") {
		t.Fatalf("session = %+v", info)
	}
	var file string
	waitFor(t, "the task's path typed", func() bool {
		lines, _ := c.Tail(ctx, info.ID, 20)
		out := strings.Join(lines, "\n")
		if i := strings.Index(out, "Read your task in "); i >= 0 {
			file = strings.Fields(out[i+len("Read your task in "):])[0]
			return true
		}
		return false
	})
	if b, err := os.ReadFile(file); err != nil || strings.TrimSpace(string(b)) != "Write the docs" {
		t.Fatalf("task file %s: %q, %v", file, b, err)
	}
	if _, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell", Prompt: "ls"}); err == nil {
		t.Fatal("a shell took a task")
	}
}

func TestOriginFromComm(t *testing.T) {
	for comm, want := range map[string]string{
		"Grok Bot": protocol.OriginGrokBot, "Grok Bot Helper": protocol.OriginGrokBot, "grok-bot": protocol.OriginGrokBot,
		"grokbot": protocol.OriginGrokBot, "Grok": "", "zsh": "", "grok": "", "Grok Build": "",
	} {
		if got := daemon.OriginFromComm(comm); got != want {
			t.Errorf("OriginFromComm(%q) = %q, want %q", comm, got, want)
		}
	}
}

// fakeBot: as "Grok Bot" (PANAL_FAKE_BOT=bot) it runs its tool, the
// test binary again under its own name (PANAL_FAKE_BOT=tool), which sends
// the request in PANAL_FAKE_BOT_REQ to the socket PANAL_FAKE_BOT_SOCK and
// prints the reply.
func fakeBot() {
	if os.Getenv("PANAL_FAKE_BOT") == "bot" {
		cmd := exec.Command(os.Getenv("PANAL_FAKE_BOT_EXE"))
		cmd.Env = append(os.Environ(), "PANAL_FAKE_BOT=tool")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	conn, err := net.Dial("unix", os.Getenv("PANAL_FAKE_BOT_SOCK"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer conn.Close()
	fmt.Fprintln(conn, os.Getenv("PANAL_FAKE_BOT_REQ"))
	line, _ := bufio.NewReader(conn).ReadString('\n')
	fmt.Print(line)
}

// The real check: a request from a process under one named "Grok Bot".
func TestOriginFromProcessTree(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c, p := botDaemon(t, nil)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "app")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	bot := filepath.Join(t.TempDir(), "Grok Bot")
	if err := os.WriteFile(bot, b, 0o700); err != nil {
		t.Fatal(err)
	}
	ask := func(req string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, bot)
		cmd.Env = append(os.Environ(), "PANAL_FAKE_BOT=bot", "PANAL_FAKE_BOT_EXE="+exe,
			"PANAL_FAKE_BOT_SOCK="+p.Socket(), "PANAL_FAKE_BOT_REQ="+req)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	if out := ask(`{"id":1,"method":"project.remove","params":{"id":"` + proj.ID + `"}}`); !strings.Contains(out, apierr.BotForbidden) {
		t.Fatalf("reply from under Grok Bot: %s", out)
	}
	if out := ask(`{"id":2,"method":"project.list"}`); !strings.Contains(out, `"app"`) {
		t.Fatalf("a read from under Grok Bot: %s", out)
	}
	if ps, _ := c.ProjectList(ctx); len(ps) != 1 {
		t.Fatalf("projects = %+v", ps)
	}
	// The same from the test's own tree is the user's.
	if err := c.ProjectRemove(ctx, proj.ID); err != nil {
		t.Fatal(err)
	}
}

func TestBotLaunchAutoApproved(t *testing.T) {
	defer daemon.SetMaxAutoBotSessions(1)()
	armed, origin := armedBot()
	c, _, srv := botDaemonSrv(t, origin)
	ctx := ctxT(t)
	proj, err := c.ProjectAdd(ctx, tempRepo(t), "app")
	if err != nil {
		t.Fatal(err)
	}
	// panal's own sessions (a fixer, a reviewer) take no bot's place.
	for _, o := range []string{protocol.OriginFixer, protocol.OriginReviewer} {
		own, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: "app", ProfileID: "catagent"})
		if err != nil {
			t.Fatal(err)
		}
		srv.SetOrigin(own.ID, o)
	}
	events, err := c.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer events.Close()
	autoEvents := make(chan protocol.Event, 16)
	go func() {
		for {
			ev, err := events.Next()
			if err != nil {
				return
			}
			if ev.Type == protocol.EventLaunch && ev.AttentionKind == "auto" {
				autoEvents <- ev
			}
		}
	}()

	// Only the user turns it on.
	on := true
	armed.Store(true)
	if _, err := c.UpdateProject(ctx, protocol.ProjectUpdateParams{ID: proj.ID, AutoApproveBots: &on}); err == nil {
		t.Fatal("Grok Bot turned on its own auto-approval")
	} else if code, _, _ := apierr.Code(err); code != apierr.BotForbidden {
		t.Fatalf("bot's project update: %v (code %q)", err, code)
	}
	if p, err := c.UpdateProject(ctx, protocol.ProjectUpdateParams{ID: proj.ID, AutoApproveBots: &on}); err != nil || !p.AutoApproveBots {
		t.Fatalf("user's project update: %+v %v", p, err)
	}

	wt := protocol.SpawnParams{ProjectID: "app", ProfileID: "catagent", Mode: protocol.ModeWorktree, Prompt: "Write the notes"}
	armed.Store(true)
	first, err := c.Spawn(ctx, wt)
	if err != nil {
		t.Fatal(err)
	}
	if first.Origin != protocol.OriginGrokBot || first.Mode != protocol.ModeWorktree {
		t.Fatalf("auto-approved session = %+v", first)
	}
	select {
	case ev := <-autoEvents:
		if ev.SessionID != first.ID || ev.Source != protocol.OriginGrokBot || ev.ProjectID != proj.ID || !ev.Raised {
			t.Fatalf("auto launch event = %+v", ev)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the user was not told of the auto-approved launch")
	}

	// Past the limit, and in the project folder, it asks again.
	reject := func(what string, p protocol.SpawnParams) {
		t.Helper()
		ch := botSpawn(t, c, armed, p)
		ls, _ := c.Launches(ctx)
		if err := c.LaunchDecide(ctx, ls[0].ID, false); err != nil {
			t.Fatal(err)
		}
		if r := recv(t, ch); r.err == nil {
			t.Fatalf("%s: started without asking: %+v", what, r.info)
		}
	}
	reject("past the limit", wt)
	if _, err := c.Kill(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the bot's session exited", func() bool { return findSession(t, c, first.ID).State == "exited" })
	folder := wt
	folder.Mode = ""
	reject("in the project folder", folder)

	// Room again: a new worktree starts at once.
	armed.Store(true)
	second, err := c.Spawn(ctx, wt)
	if err != nil || second.Origin != protocol.OriginGrokBot {
		t.Fatalf("second auto launch: %+v %v", second, err)
	}

	// Turned off, it asks.
	off := false
	if _, err := c.UpdateProject(ctx, protocol.ProjectUpdateParams{ID: proj.ID, AutoApproveBots: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Kill(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second session exited", func() bool { return findSession(t, c, second.ID).State == "exited" })
	reject("turned off", wt)
}
