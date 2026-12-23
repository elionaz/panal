package daemon_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/protocol"
)

// needsPR is a gh pr list entry: number, branch, author and the
// conclusion of its one check ("" for none).
func needsPR(n int, branch, author, check string) string {
	rollup := "[]"
	if check != "" {
		rollup = `[{"__typename":"CheckRun","name":"ci","status":"COMPLETED","conclusion":"` + check + `"}]`
	}
	return `{"number":` + strconv.Itoa(n) + `,"title":"PR ` + strconv.Itoa(n) + `","state":"OPEN","url":"https://github.com/acme/app/pull/` +
		strconv.Itoa(n) + `","baseRefName":"main","headRefName":"` + branch + `","headRefOid":"sha` + strconv.Itoa(n) +
		`","isCrossRepository":false,"author":{"login":"` + author + `"},"updatedAt":"2026-12-13T10:00:00Z","statusCheckRollup":` + rollup + `}`
}

// needsGH is a fake gh whose open and merged lists are read from files the
// test rewrites.
func needsGH(t *testing.T) (open, closed string) {
	t.Helper()
	dir := t.TempDir()
	open, closed = filepath.Join(dir, "open.json"), filepath.Join(dir, "closed.json")
	script := `#!/bin/sh
case "$*" in
  "pr list"*"--state open"*) cat '` + open + `' ;;
  "pr list"*"--state closed"*) cat '` + closed + `' ;;
  "pr list"*) echo '[]' ;;
  *) echo "fake gh: $*" >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	testExtraPath.Store(dir)
	t.Cleanup(func() { testExtraPath.Store("") })
	return open, closed
}

func writeList(t *testing.T, path string, prs ...string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("["+strings.Join(prs, ",")+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// forge.needs keeps panal's pull requests (a session's branch) and the
// merged ones of its sessions, and every project's open count; the app is
// told when what an open one shows changes, also with no live session
// left (the project has an open pull request of panal's).
func TestForgeNeeds(t *testing.T) {
	defer daemon.SetProjectPRPoll(50 * time.Millisecond)()
	defer daemon.SetProjectPRTTL(20 * time.Millisecond)()
	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	repo := tempRepo(t)
	gitT(t, repo, "remote", "add", "origin", "https://github.com/acme/app.git")
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitT(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	proj, err := c.ProjectAdd(ctx, repo, "app")
	if err != nil {
		t.Fatal(err)
	}
	open, closed := needsGH(t)
	writeList(t, open, needsPR(12, "feat/x", "me", "SUCCESS"), needsPR(20, "people/fix", "alice", ""))
	merged := strings.Replace(needsPR(7, "feat/done", "me", ""), `"state":"OPEN"`, `"state":"MERGED"`, 1)
	writeList(t, closed, merged, strings.Replace(needsPR(5, "old", "bob", ""), `"state":"OPEN"`, `"state":"MERGED"`, 1))
	var ids []string
	for _, b := range []string{"feat/x", "feat/done"} {
		s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat", Mode: protocol.ModeWorktree, Branch: b})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, s.ID)
	}

	res, err := c.ForgeNeeds(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 1 || res.Open[0].PR.Number != 12 || res.Open[0].SessionID != ids[0] || res.Open[0].ProjectID != proj.ID ||
		res.Open[0].PR.Checks.State != forge.ChecksPassing {
		t.Fatalf("open: %+v", res.Open)
	}
	if len(res.Merged) != 1 || res.Merged[0].PR.Number != 7 || res.Merged[0].SessionID != ids[1] {
		t.Fatalf("merged: %+v", res.Merged)
	}
	if res.Counts[proj.ID] != 2 || res.Fixes[proj.ID] == "" {
		t.Fatalf("counts / fixes: %+v %+v", res.Counts, res.Fixes)
	}

	// No live session left: the open pull request of panal's keeps the
	// project watched, and a check that turns red (same count) is told.
	for _, id := range ids {
		if _, err := c.Kill(ctx, id); err != nil {
			t.Fatal(err)
		}
		waitState(t, c, id, "exited")
	}
	// A loop round that still saw them alive is over.
	time.Sleep(200 * time.Millisecond)
	events := eventStream(t, c, "")
	writeList(t, open, needsPR(12, "feat/x", "me", "FAILURE"), needsPR(20, "people/fix", "alice", ""))
	waitEvent(t, events, "checks changed", func(e protocol.Event) bool {
		return e.Type == protocol.EventForgeProject && e.ProjectID == proj.ID && e.PRCount != nil && *e.PRCount == 2
	})
	res, err = c.ForgeNeeds(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 1 || res.Open[0].PR.Checks.State != forge.ChecksFailing {
		t.Fatalf("after the check failed: %+v", res.Open)
	}
}
