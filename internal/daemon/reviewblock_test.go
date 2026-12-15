package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/paths"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
)

// blockSetup is a daemon whose projects block merges, project "app" with
// a session on feat/x (pull request #12 at head) and a fake gh logging to
// log. Reviewers: changer, approver, slow (never gives a verdict).
func blockSetup(t *testing.T, cli string) (c *client.Client, p paths.Paths, stop func(), proj project.Project, author protocol.SessionInfo, head, log string) {
	t.Helper()
	c, p, stop = startDaemon(t)
	var err error
	ctx := ctxT(t)
	if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\nmessages:\n  enabled: true\n  auto_deliver: false\nreview:\n  block: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	changes := cli + " review submit --verdict changes --summary 'needs work' --finding 'add a test'; sleep 30"
	approve := cli + " review submit --verdict approve --summary 'good'; sleep 30"
	if err := os.WriteFile(p.Profiles(), []byte(testProfiles+`- id: changer
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+changes+`"]
- id: approver
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+approve+`"]
- id: slow
  cmd: /usr/bin/env
  args: ["sh", "-c", "sleep 30"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := tempRepo(t)
	gitT(t, repo, "remote", "add", "origin", "https://github.com/acme/app.git")
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitT(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	proj, err = c.ProjectAdd(ctx, repo, "app")
	if err != nil {
		t.Fatal(err)
	}
	author, err = c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell", Mode: protocol.ModeWorktree, Branch: "feat/x"})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(author.WorktreePath, "a.txt"), []byte("two\n"), 0o644)
	gitT(t, author.WorktreePath, "commit", "-q", "-am", "change a")
	head = strings.TrimSpace(gitT(t, author.WorktreePath, "rev-parse", "HEAD"))
	log = filepath.Join(t.TempDir(), "gh.log")
	dir := t.TempDir()
	// With an "offline" file next to the log, statuses fail (logged as
	// OFFLINE, so the log's status lines are the ones set).
	script := `#!/bin/sh
case "$*" in
  "api -X POST repos/acme/app/statuses/"*) [ -e '` + filepath.Join(filepath.Dir(log), "offline") + `' ] && { echo "OFFLINE $*" >> '` + log + `'; exit 1; } ;;
esac
echo "$*" >> '` + log + `'
case "$*" in
  "pr list"*"--head feat/x"*) echo '[{"number":12,"title":"Add x","state":"OPEN","url":"https://github.com/acme/app/pull/12","baseRefName":"main","headRefName":"feat/x","headRefOid":"` + head + `","statusCheckRollup":[]}]' ;;
  "pr list"*) echo '[]' ;;
  "repo view"*) echo '{"squashMergeAllowed":true}' ;;
  "pr view 12"*) echo '{"state":"OPEN","headRefName":"feat/x","isCrossRepository":false}' ;;
  "pr comment"*|"pr merge"*|"api -X POST repos/acme/app/statuses/"*) ;;
  *) echo "fake gh: $*" >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	testExtraPath.Store(dir)
	t.Cleanup(func() { testExtraPath.Store("") })
	return c, p, stop, proj, author, head, log
}

// With review.block, each review sets the panal/review status on the
// commit it looked at, and panal merges only what the reviewer approved
// at the latest commit, unless forced.
func TestReviewBlock(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	c, _, stop, proj, author, head, log := blockSetup(t, cli)
	defer stop()
	ctx := ctxT(t)
	logged := func(s string) bool { b, _ := os.ReadFile(log); return strings.Contains(string(b), s) }
	ref := protocol.ForgeRef{SessionID: author.ID}
	merge := protocol.ForgeMergeParams{ForgeRef: ref, Number: 12, Method: "squash"}

	// No review yet: refused.
	if _, err := c.ForgeMerge(ctx, merge); !hasCode(err, apierr.ReviewBlocksMerge) {
		t.Fatalf("merge without a review: %v", err)
	}
	// Changes asked: pending, then failure on the commit; still refused.
	r, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "changer"})
	if err != nil {
		t.Fatal(err)
	}
	status := "api -X POST repos/acme/app/statuses/" + head + " -f state="
	// The last status set is the verdict (a quick one may come before
	// "pending" is set: then pending is skipped, never set after it).
	lastStatus := func() string {
		b, _ := os.ReadFile(log)
		last := ""
		for _, l := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(l, status) {
				last = strings.Fields(strings.TrimPrefix(l, status))[0]
			}
		}
		return last
	}
	waitFor(t, "the failure status", func() bool { return logged(status + "failure -f context=panal/review") })
	if got := reviewOf(t, c, proj.ID, r.ID); got.State != protocol.ReviewChanges || got.Warning != "" {
		t.Fatalf("review: %+v", got)
	}
	if _, err := c.ForgeMerge(ctx, merge); !hasCode(err, apierr.ReviewBlocksMerge) {
		t.Fatalf("merge with changes asked: %v", err)
	}
	if l := lastStatus(); l != "failure" {
		t.Fatalf("last status %q after changes asked", l)
	}
	if logged("pr merge") {
		t.Fatal("merged while blocked")
	}
	// Told to: it merges anyway, not pinned to a commit.
	forced := merge
	forced.Force = true
	if _, err := c.ForgeMerge(ctx, forced); err != nil || !logged("pr merge 12 -R acme/app --squash") || logged("--match-head-commit") {
		b, _ := os.ReadFile(log)
		t.Fatalf("forced merge: %v\n%s", err, b)
	}
	// Approved at the latest commit: success, and the merge goes through,
	// pinned to that commit.
	r2, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "approver"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approval", func() bool { return reviewOf(t, c, proj.ID, r2.ID).State == protocol.ReviewApproved })
	waitFor(t, "the success status", func() bool { return logged(status + "success -f context=panal/review") })
	if l := lastStatus(); l != "success" {
		t.Fatalf("last status %q after the approval", l)
	}
	if _, err := c.ForgeMerge(ctx, merge); err != nil {
		t.Fatal(err)
	}
	if !logged("pr merge 12 -R acme/app --squash --match-head-commit " + head) {
		b, _ := os.ReadFile(log)
		t.Fatalf("merge not pinned to the approved commit:\n%s", b)
	}
	// A project without blocking: no check, no status.
	if _, err := c.UpdateProject(ctx, protocol.ProjectUpdateParams{ID: proj.ID, ReviewBlock: ptrS2(false)}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(log)
	r3, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "changer"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "round 3's verdict", func() bool { return reviewOf(t, c, proj.ID, r3.ID).State == protocol.ReviewChanges })
	if _, err := c.ForgeMerge(ctx, merge); err != nil {
		t.Fatalf("merge in a project that does not block: %v", err)
	}
	after, _ := os.ReadFile(log)
	if strings.Count(string(after), "statuses/") != strings.Count(string(before), "statuses/") {
		t.Fatal("a status set in a project that does not block")
	}
}

func ptrS2(b bool) *bool { return &b }

// The merge gate's repository check: the project's own repository, not
// another one, and an error (not a no) when git fails, so the gate fails
// closed.
func TestOwnRepo(t *testing.T) {
	ctx := ctxT(t)
	repo := tempRepo(t)
	gitT(t, repo, "remote", "add", "origin", "git@github.com:Acme/App.git")
	if own, err := daemon.OwnRepo(ctx, repo, "https://github.com/acme/app"); err != nil || !own {
		t.Fatalf("own repository: %v, %v", own, err)
	}
	if own, err := daemon.OwnRepo(ctx, repo, "https://github.com/acme/api.git"); err != nil || own {
		t.Fatalf("another repository: %v, %v", own, err)
	}
	// A folder of repositories in subfolders: none of them is its own.
	if own, err := daemon.OwnRepo(ctx, t.TempDir(), "https://github.com/acme/app"); err != nil || own {
		t.Fatalf("not a repository: %v, %v", own, err)
	}
	if _, err := daemon.OwnRepo(ctx, repo, "not a url"); err == nil {
		t.Fatal("an unknown remote URL is not an error")
	}
	// git fails reading the remotes: an error.
	cfg := filepath.Join(repo, ".git", "config")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, append(b, []byte("\n[remote \"broken\"\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if own, err := daemon.OwnRepo(ctx, repo, "https://github.com/acme/app"); err == nil {
		t.Fatalf("a broken repository: %v, no error", own)
	}
}

// A review running when the daemon stops fails at the next start, and its
// pending status on the host becomes an error.
func TestReviewBlockRestart(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	c, p, stop, _, author, head, log := blockSetup(t, cli)
	stopped := false
	defer func() {
		if !stopped {
			stop()
		}
	}()
	ctx := ctxT(t)
	logged := func(s string) bool { b, _ := os.ReadFile(log); return strings.Contains(string(b), s) }
	status := "api -X POST repos/acme/app/statuses/" + head + " -f state="
	if _, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{SessionID: author.ID}, ProfileID: "slow"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the pending status", func() bool { return logged(status + "pending -f context=panal/review") })
	stop()
	stopped = true
	_, stop2 := restartDaemon(t, p)
	defer stop2()
	waitFor(t, "the error status", func() bool { return logged(status + "error -f context=panal/review") })
}

// A review that left pending on the host is not set at start over a newer
// review of the same commit: the commit keeps the newer verdict.
func TestReviewBlockSuperseded(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	c, p, stop, proj, author, head, log := blockSetup(t, cli)
	stops := []func(){stop}
	defer func() {
		for _, f := range stops {
			if f != nil {
				f()
			}
		}
	}()
	stopNow := func() { stops[len(stops)-1](); stops[len(stops)-1] = nil }
	ctx := ctxT(t)
	read := func(path string) string { b, _ := os.ReadFile(path); return string(b) }
	status := "api -X POST repos/acme/app/statuses/" + head + " -f state="
	lastStatus := func() string {
		last := ""
		for _, l := range strings.Split(read(log), "\n") {
			if strings.HasPrefix(l, status) {
				last = strings.Fields(strings.TrimPrefix(l, status))[0]
			}
		}
		return last
	}
	ref := protocol.ForgeRef{SessionID: author.ID}
	first, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "slow"})
	if err != nil {
		t.Fatal(err)
	}
	// Each stop waits for the status to be kept in reviews.json: a
	// stopped daemon's goroutines live on in the test process, and a late
	// write would put back its own list over the next daemon's.
	saved := func(state string) func() bool {
		return func() bool { return strings.Contains(read(p.Reviews()), `"hostStatus": "`+state+`"`) }
	}
	waitFor(t, "the pending status", saved("pending"))
	// Cut by a stop with the host offline (the reviewer may die before
	// the daemon does, and its error not be set either), and still
	// offline at the next start: the first review stays pending. The log
	// starts again, so what follows is the retry at start.
	offline := filepath.Join(filepath.Dir(log), "offline")
	if err := os.WriteFile(offline, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stopNow()
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c, stop = restartDaemon(t, p)
	stops = append(stops, stop)
	waitFor(t, "the failed retry", func() bool { return strings.Contains(read(log), "OFFLINE "+status+"error") })
	waitFor(t, "the retry's warning", func() bool { return reviewOf(t, c, proj.ID, first.ID).Warning != "" })
	os.Remove(offline)
	// A newer review of the same commit approves.
	if _, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "approver"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the success status", saved("success"))
	stopNow()
	_, stop = restartDaemon(t, p)
	stops = append(stops, stop)
	// The first review is dropped at start, not set over the approval.
	waitFor(t, "the superseded review", func() bool { return !strings.Contains(read(p.Reviews()), `"hostStatus": "pending"`) })
	if got := lastStatus(); got != "success" {
		t.Fatalf("last status %q, log:\n%s", got, read(log))
	}
}
