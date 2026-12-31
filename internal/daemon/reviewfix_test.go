package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/protocol"
)

// The reviewer asks for changes on alice's pull request, which no session
// works on: with fix auto, a new session makes them on its branch; with
// ask, only when asked, in the worktree the first one left.
func TestReviewFix(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	c, p, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\nmessages:\n  enabled: true\n  auto_deliver: false\nreview:\n  fix: auto\n  fix_agent: cat\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	changes := cli + " review submit --verdict changes --summary 'needs work' --finding 'add a test'; sleep 30"
	if err := os.WriteFile(p.Profiles(), []byte(testProfiles+`- id: changer
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+changes+`"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := tempRepo(t)
	gitT(t, repo, "remote", "add", "origin", "https://github.com/acme/app.git")
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitT(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	// alice's branch: one commit fetched from the host, the local branch
	// one behind it (in no work tree).
	gitT(t, repo, "switch", "-q", "-c", "people/fix")
	old := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD"))
	os.WriteFile(filepath.Join(repo, "fix.txt"), []byte("fix\n"), 0o644)
	gitT(t, repo, "add", "fix.txt")
	gitT(t, repo, "commit", "-q", "-m", "fix")
	fix := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD"))
	gitT(t, repo, "switch", "-q", "-")
	gitT(t, repo, "branch", "-f", "people/fix", old)
	proj, err := c.ProjectAdd(ctx, repo, "app")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "gh.log")
	projectGH(t, "none", fix, log)

	rv, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{ProjectID: proj.ID, Number: 20}, ProfileID: "changer"})
	if err != nil {
		t.Fatal(err)
	}
	var got protocol.Review
	waitFor(t, "the fixer", func() bool { got = reviewOf(t, c, proj.ID, rv.ID); return got.Fixer != "" })
	if got.State != protocol.ReviewChanges || got.Warning != "" {
		t.Fatalf("review: %+v", got)
	}
	fixer := findSession(t, c, got.Fixer)
	if fixer.Name != "fix #20" || fixer.ProfileID != "cat" || fixer.WorktreePath == "" || fixer.Origin != protocol.OriginFixer {
		t.Fatalf("fixer: %+v", fixer)
	}
	// On the pull request's own branch, at its head, pushing to origin.
	if b := strings.TrimSpace(gitT(t, fixer.WorktreePath, "rev-parse", "--abbrev-ref", "HEAD")); b != "people/fix" {
		t.Fatalf("branch %q", b)
	}
	if h := strings.TrimSpace(gitT(t, fixer.WorktreePath, "rev-parse", "HEAD")); h != fix {
		t.Fatalf("head %s, want %s", h, fix)
	}
	if r := strings.TrimSpace(gitT(t, repo, "config", "branch.people/fix.remote")); r != "origin" {
		t.Fatalf("remote %q", r)
	}
	// It is now #20's session; a second fix is refused.
	res, err := c.ForgeProject(ctx, proj.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.Open {
		if it.PR.Number == 20 && (it.SessionID != fixer.ID || !it.SessionLive || !it.Fixing) {
			t.Fatalf("#20: %+v", it)
		}
	}
	if res.Reviewer.Fix != "auto" || res.Reviewer.FixAgent != "cat" {
		t.Fatalf("reviewer: %+v", res.Reviewer)
	}
	if _, err := c.ReviewFix(ctx, protocol.ReviewFixParams{ProjectID: proj.ID, Number: 20}); err == nil {
		t.Fatal("fixed twice")
	}

	// Its session ends; with ask, the next changes wait for the user.
	if _, err := c.UpdateProject(ctx, protocol.ProjectUpdateParams{ID: proj.ID, ReviewFix: ptrS("ask")}); err != nil {
		t.Fatal(err)
	}
	if k, err := c.Kill(ctx, fixer.ID); err != nil || k.State != "exited" {
		t.Fatalf("kill: %+v, %v", k, err)
	}
	rv2, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{ProjectID: proj.ID, Number: 20}, ProfileID: "changer"})
	if err != nil {
		t.Fatal(err)
	}
	if rv2.Round != 2 || rv2.WorktreeID != fixer.WorktreeID {
		t.Fatalf("round 2: %+v", rv2)
	}
	// The verdict's last step: nobody got the changes (with auto, the fix
	// would have taken them instead).
	waitFor(t, "round 2's verdict", func() bool { return reviewOf(t, c, proj.ID, rv2.ID).Warning != "" })
	if r := reviewOf(t, c, proj.ID, rv2.ID); r.State != protocol.ReviewChanges || r.Fixer != "" || !strings.Contains(r.Warning, "no session") {
		t.Fatalf("fixed without asking: %+v", r)
	}
	r, err := c.ReviewFix(ctx, protocol.ReviewFixParams{ProjectID: proj.ID, Number: 20, ProfileID: "cat"})
	if err != nil {
		t.Fatal(err)
	}
	again := findSession(t, c, r.Fixer)
	if again.WorktreeID != fixer.WorktreeID {
		t.Fatalf("not in the worktree it left: %+v", again)
	}

	// A live session in another worktree went through the pull request's
	// branch and is on its own now: the changes are its own business, no
	// second agent is started in its folder, and the item has it live.
	if k, err := c.Kill(ctx, again.ID); err != nil || k.State != "exited" {
		t.Fatalf("kill: %+v, %v", k, err)
	}
	if _, err := c.WorktreeRemove(ctx, protocol.WorktreeRemoveParams{ID: fixer.WorktreeID, Force: true}); err != nil {
		t.Fatal(err)
	}
	other, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat", Mode: protocol.ModeWorktree, Branch: "feat/a"})
	if err != nil {
		t.Fatal(err)
	}
	gitT(t, other.WorktreePath, "switch", "-q", "people/fix")
	waitFor(t, "the worktree to note the branch", func() bool {
		_, _ = c.Notify(ctx, other.ID, "idle")
		res, _ := c.ForgeProject(ctx, proj.ID, false)
		for _, it := range res.Open {
			if it.PR.Number == 20 && it.WorktreeID == other.WorktreeID {
				return true
			}
		}
		return false
	})
	gitT(t, other.WorktreePath, "switch", "-q", "feat/a")
	res, _ = c.ForgeProject(ctx, proj.ID, false)
	for _, it := range res.Open {
		if it.PR.Number == 20 && (it.SessionID != "" || !it.SessionLive) {
			t.Fatalf("#20: %+v", it)
		}
	}
	if _, err := c.ReviewFix(ctx, protocol.ReviewFixParams{ProjectID: proj.ID, Number: 20}); err == nil || !strings.Contains(err.Error(), "a session works on") {
		t.Fatalf("fixed under a live session: %v", err)
	}
}

func ptrS(s string) *string { return &s }
