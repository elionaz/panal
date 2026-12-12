package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/protocol"
)

// autoGH is a fake gh for pull request #12 of feat/x whose head and
// checks state are read from files in dir at each call (the test moves
// them), logging every call to dir/gh.log.
func autoGH(t *testing.T, dir string) {
	t.Helper()
	bin := t.TempDir()
	script := `#!/bin/sh
echo "$*" >> '` + dir + `/gh.log'
head=$(cat '` + dir + `/head')
checks=$(cat '` + dir + `/checks')
case "$*" in
  "pr list"*"--head feat/x"*) echo '[{"number":12,"title":"Add x","state":"OPEN","url":"https://github.com/acme/app/pull/12","baseRefName":"main","headRefName":"feat/x","headRefOid":"'$head'","statusCheckRollup":[{"__typename":"CheckRun","name":"ci","status":"'$checks'","conclusion":"SUCCESS"}]}]' ;;
  "pr list"*) echo '[]' ;;
  "pr view"*) echo '{"state":"OPEN","headRefName":"feat/x","isCrossRepository":false}' ;;
  "repo view"*) echo '{"squashMergeAllowed":true}' ;;
  "pr comment"*|"pr merge"*) ;;
  *) echo "fake gh: $*" >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	testExtraPath.Store(bin)
	t.Cleanup(func() { testExtraPath.Store("") })
}

func TestReviewAutomatic(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	defer daemon.SetReviewPoll(50 * time.Millisecond)()
	var mu sync.Mutex
	var notes []string
	c, p, stop := startDaemonWith(t, func(n daemon.Notification) {
		mu.Lock()
		notes = append(notes, n.Body)
		mu.Unlock()
	})
	defer stop()
	noted := func(sub string) bool {
		mu.Lock()
		defer mu.Unlock()
		for _, n := range notes {
			if strings.Contains(n, sub) {
				return true
			}
		}
		return false
	}
	ctx := ctxT(t)
	if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\nnotify:\n  enabled: true\nmessages:\n  enabled: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	approve := cli + " review submit --verdict approve --summary 'all good'; sleep 30"
	if err := os.WriteFile(p.Profiles(), []byte(testProfiles+`- id: approver
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+approve+`"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	logged := func(sub string) bool {
		b, _ := os.ReadFile(dir + "/gh.log")
		return strings.Contains(string(b), sub)
	}
	setGH := func(head, checks string) {
		os.WriteFile(dir+"/head", []byte(head), 0o644)
		os.WriteFile(dir+"/checks", []byte(checks), 0o644)
	}

	repo := tempRepo(t)
	gitT(t, repo, "remote", "add", "origin", "https://github.com/acme/app.git")
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitT(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	proj, err := c.ProjectAdd(ctx, repo, "app")
	if err != nil {
		t.Fatal(err)
	}
	// The author: an agent (shells are not reviewed), idle.
	author, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat", Mode: protocol.ModeWorktree, Branch: "feat/x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Notify(ctx, author.ID, "idle"); err != nil {
		t.Fatal(err)
	}
	commit := func(text string) string {
		os.WriteFile(filepath.Join(author.WorktreePath, "a.txt"), []byte(text), 0o644)
		gitT(t, author.WorktreePath, "commit", "-q", "-am", text)
		return strings.TrimSpace(gitT(t, author.WorktreePath, "rev-parse", "HEAD"))
	}
	head1 := commit("two\n")
	setGH(head1, "IN_PROGRESS")
	autoGH(t, dir)

	// Off: nothing happens while the PR waits.
	waitFor(t, "a few looks", func() bool { return true })
	on, merge, rounds, agent := true, true, 1, "approver"
	if _, err := c.UpdateProject(ctx, protocol.ProjectUpdateParams{ID: proj.ID, ReviewAuto: &on, ReviewAutoMerge: &merge,
		ReviewRounds: &rounds, ReviewProfile: &agent}); err != nil {
		t.Fatal(err)
	}

	// Reviewed by itself and approved; checks still running: not merged.
	waitFor(t, "the approval", func() bool {
		rs, err := c.Reviews(ctx, proj.ID)
		return err == nil && len(rs) == 1 && rs[0].State == protocol.ReviewApproved && rs[0].HeadSHA == head1
	})
	waitFor(t, "the approval's notification", func() bool { return noted("approved pull request #12 (round 1)") })
	if logged("pr merge") {
		t.Fatal("merged with checks running")
	}

	// Checks pass: merged at the approved commit, once.
	setGH(head1, "COMPLETED")
	waitFor(t, "the merge", func() bool { return logged("pr merge 12 -R acme/app --squash --match-head-commit " + head1) })
	waitFor(t, "the merge's notification", func() bool { return noted("#12") && noted("queued") })

	// A new push: its one round is used, so no new review; the user is told.
	head2 := commit("three\n")
	setGH(head2, "IN_PROGRESS")
	waitFor(t, "the rounds notification", func() bool { return noted("automatic reviews are used up") })
	if rs, _ := c.Reviews(ctx, proj.ID); len(rs) != 1 {
		t.Fatalf("reviews after the limit: %+v", rs)
	}
	b, _ := os.ReadFile(dir + "/gh.log")
	if n := strings.Count(string(b), "pr merge"); n != 1 {
		t.Fatalf("%d merges:\n%s", n, b)
	}
}
