package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/protocol"
)

// With review.block, each review sets the panal/review status on the
// commit it looked at, and panal merges only what the reviewer approved
// at the latest commit, unless forced.
func TestReviewBlock(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	c, p, stop := startDaemon(t)
	defer stop()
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
`), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := tempRepo(t)
	gitT(t, repo, "remote", "add", "origin", "https://github.com/acme/app.git")
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitT(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	proj, err := c.ProjectAdd(ctx, repo, "app")
	if err != nil {
		t.Fatal(err)
	}
	author, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell", Mode: protocol.ModeWorktree, Branch: "feat/x"})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(author.WorktreePath, "a.txt"), []byte("two\n"), 0o644)
	gitT(t, author.WorktreePath, "commit", "-q", "-am", "change a")
	head := strings.TrimSpace(gitT(t, author.WorktreePath, "rev-parse", "HEAD"))
	log := filepath.Join(t.TempDir(), "gh.log")
	dir := t.TempDir()
	script := `#!/bin/sh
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
