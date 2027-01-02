package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/protocol"
)

func TestWorktreeTeardown(t *testing.T) {
	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxLong(t)
	repo := tempRepo(t)
	logf := filepath.Join(t.TempDir(), "teardown.log")
	cfg := filepath.Join(repo, ".panal.yaml")
	setTeardown := func(cmd string) {
		t.Helper()
		if err := os.WriteFile(cfg, []byte("worktree:\n  teardown: '"+cmd+"'\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	logCmd := `echo "$PANAL_WORKTREE_ID $(basename "$PWD")" >> ` + logf
	setTeardown(logCmd)
	proj, err := c.ProjectAdd(ctx, repo, "teardown")
	if err != nil {
		t.Fatal(err)
	}
	logged := func() string {
		b, _ := os.ReadFile(logf)
		return string(b)
	}
	gone := func(dir string) bool {
		_, err := os.Stat(dir)
		return os.IsNotExist(err)
	}

	// The dry run names the command; untrusted, a removal is refused and
	// nothing runs or goes.
	a, aDir := orphanWorktree(t, c, proj.ID)
	dry, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: a, DryRun: true})
	if err != nil || dry.Teardown == nil || dry.Teardown.Command != logCmd || dry.Teardown.Trusted || dry.Teardown.File != cfg {
		t.Fatalf("dry run = %+v, %v", dry.Teardown, err)
	}
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: a}); !hasCode(err, apierr.TeardownUntrusted) {
		t.Fatalf("untrusted remove: %v", err)
	}
	if gone(aDir) || logged() != "" {
		t.Fatal("a refused removal ran or removed something")
	}

	// Trusted: it runs in the worktree, then the worktree goes.
	res, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: a, TrustTeardown: true})
	if err != nil || !res.Removed || res.TeardownError != "" {
		t.Fatalf("trusted remove = %+v, %v", res, err)
	}
	if got := logged(); got != a+" "+a+"\n" || !gone(aDir) {
		t.Fatalf("log = %q, gone %v", got, gone(aDir))
	}

	// Trusted once: the next removal runs it without asking; the dry run
	// says it is trusted.
	b, _ := orphanWorktree(t, c, proj.ID)
	if dry, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: b, DryRun: true}); err != nil || dry.Teardown == nil || !dry.Teardown.Trusted {
		t.Fatalf("dry run (trusted) = %+v, %v", dry.Teardown, err)
	}
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: b}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(logged(), b+" "+b+"\n") {
		t.Fatalf("log = %q", logged())
	}

	// A worktree that would lose work isn't torn down.
	d, dDir := orphanWorktree(t, c, proj.ID)
	os.WriteFile(filepath.Join(dDir, "work.txt"), []byte("x\n"), 0o644)
	before := logged()
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: d}); !hasCode(err, apierr.WorktreeDirty) {
		t.Fatalf("dirty remove: %v", err)
	}
	if logged() != before || gone(dDir) {
		t.Fatal("teardown ran for a refused removal")
	}

	// Skipped: removed without running it.
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: d, Force: true, SkipTeardown: true}); err != nil || !gone(dDir) {
		t.Fatalf("skip teardown: %v", err)
	}
	if logged() != before {
		t.Fatal("skipped teardown ran")
	}

	// A changed command asks again; one that fails is reported and the
	// worktree goes anyway.
	setTeardown("echo boom; exit 4")
	e, eDir := orphanWorktree(t, c, proj.ID)
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: e}); !hasCode(err, apierr.TeardownUntrusted) {
		t.Fatalf("changed command: %v", err)
	}
	res, err = c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: e, TrustTeardown: true})
	if err != nil || !res.Removed || !strings.Contains(res.TeardownError, "exit 4") || !strings.Contains(res.TeardownError, "boom") || !gone(eDir) {
		t.Fatalf("failing teardown = %+v, %v", res, err)
	}
}

func TestWorktreeRemoveMergedTeardown(t *testing.T) {
	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxLong(t)
	repo := tempRepo(t)
	logf := filepath.Join(t.TempDir(), "teardown.log")
	logCmd := `basename "$PWD" >> ` + logf
	os.WriteFile(filepath.Join(repo, ".panal.yaml"), []byte("worktree:\n  teardown: '"+logCmd+"'\n"), 0o644)
	proj, err := c.ProjectAdd(ctx, repo, "merged-teardown")
	if err != nil {
		t.Fatal(err)
	}
	m, mDir := orphanWorktree(t, c, proj.ID)
	commitFile(t, mDir, "m.txt", "m\n", "m work")
	commitFile(t, repo, "m.txt", "m\n", "squashed m")

	dry, err := c.WorktreeRemoveMerged(ctx, protocol.WorktreeRemoveMergedParams{ProjectID: proj.ID, DryRun: true})
	if err != nil || len(dry.Removed) != 1 || dry.Teardown == nil || dry.Teardown.Command != logCmd || dry.Teardown.Trusted {
		t.Fatalf("dry run = %+v, %v", dry, err)
	}
	// Untrusted: the whole call is refused before anything goes.
	if _, err := c.WorktreeRemoveMerged(ctx, protocol.WorktreeRemoveMergedParams{ProjectID: proj.ID}); !hasCode(err, apierr.TeardownUntrusted) {
		t.Fatalf("untrusted: %v", err)
	}
	if len(listWorktrees(t, c, proj.ID)) != 1 {
		t.Fatal("refused call removed a worktree")
	}
	res, err := c.WorktreeRemoveMerged(ctx, protocol.WorktreeRemoveMergedParams{ProjectID: proj.ID, TrustTeardown: true})
	if err != nil || len(res.Removed) != 1 || len(res.TeardownFailed) != 0 {
		t.Fatalf("remove merged = %+v, %v", res, err)
	}
	if b, _ := os.ReadFile(logf); string(b) != m+"\n" {
		t.Fatalf("log = %q", b)
	}
}

func TestWorktreeTeardownUnreadableConfig(t *testing.T) {
	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxLong(t)
	repo := tempRepo(t)
	proj, err := c.ProjectAdd(ctx, repo, "bad-config")
	if err != nil {
		t.Fatal(err)
	}
	a, aDir := orphanWorktree(t, c, proj.ID)
	os.WriteFile(filepath.Join(repo, ".panal.yaml"), []byte("worktree: [\n"), 0o644)

	// The dry run says it can't be read; removing needs skipTeardown.
	dry, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: a, DryRun: true})
	if err != nil || dry.Teardown == nil || dry.Teardown.Error == "" || dry.Teardown.Command != "" {
		t.Fatalf("dry run = %+v, %v", dry.Teardown, err)
	}
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: a}); !hasCode(err, apierr.TeardownUnreadable) || !strings.Contains(err.Error(), "--no-teardown") {
		t.Fatalf("remove with an unreadable config: %v", err)
	}
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: a, SkipTeardown: true}); err != nil {
		t.Fatalf("remove skipping the teardown: %v", err)
	}
	if _, err := os.Stat(aDir); !os.IsNotExist(err) {
		t.Fatal("worktree still there")
	}
	if _, err := c.WorktreeRemoveMerged(ctx, protocol.WorktreeRemoveMergedParams{ProjectID: proj.ID, SkipTeardown: true}); err != nil {
		t.Fatalf("remove merged skipping the teardown: %v", err)
	}
}

func TestWorktreeTeardownWindow(t *testing.T) {
	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxLong(t)
	repo := tempRepo(t)
	dir := t.TempDir()
	started, release := filepath.Join(dir, "started"), filepath.Join(dir, "release")
	// It leaves a file of its own in the worktree and waits to be released.
	td := `touch left-behind; touch ` + started + `; while [ ! -e ` + release + ` ]; do sleep 0.05; done`
	os.WriteFile(filepath.Join(repo, ".panal.yaml"), []byte("worktree:\n  teardown: '"+td+"'\n"), 0o644)
	proj, err := c.ProjectAdd(ctx, repo, "window")
	if err != nil {
		t.Fatal(err)
	}
	a, aDir := orphanWorktree(t, c, proj.ID)
	done := make(chan error, 1)
	go func() {
		_, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: a, TrustTeardown: true})
		done <- err
	}()
	if !waitFile(t, started, 10*time.Second) {
		t.Fatal("the teardown did not start")
	}
	// While it runs: no session starts in the worktree, and a second
	// removal doesn't run it again.
	if _, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell", WorktreeID: a}); err == nil || !strings.Contains(err.Error(), "being removed") {
		t.Fatalf("spawn during the teardown: %v", err)
	}
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: a}); err == nil || !strings.Contains(err.Error(), "already being removed") {
		t.Fatalf("second removal: %v", err)
	}
	os.WriteFile(release, nil, 0o644)
	// The file it left doesn't make the (unforced) removal refuse.
	if err := <-done; err != nil {
		t.Fatalf("removal: %v", err)
	}
	if _, err := os.Stat(aDir); !os.IsNotExist(err) {
		t.Fatal("worktree still there")
	}
}
