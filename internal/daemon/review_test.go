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
	"github.com/elionaz/panal/internal/mailbox"
	"github.com/elionaz/panal/internal/protocol"
)

// reviewGH is a fake gh for pull request #12 of feat/x at head, logging
// every call to log.
func reviewGH(t *testing.T, head, log string) {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
echo "$*" >> '` + log + `'
case "$*" in
  "pr list"*"--head feat/x"*) echo '[{"number":12,"title":"Add x","state":"OPEN","url":"https://github.com/acme/app/pull/12","baseRefName":"main","headRefName":"feat/x","headRefOid":"` + head + `","statusCheckRollup":[]}]' ;;
  "pr list"*) echo '[]' ;;
  "repo view"*) echo '{"squashMergeAllowed":true}' ;;
  "pr comment"*) ;;
  *) echo "fake gh: $*" >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	testExtraPath.Store(dir)
	t.Cleanup(func() { testExtraPath.Store("") })
}

func reviewOf(t *testing.T, c *client.Client, projectID, id string) protocol.Review {
	t.Helper()
	rs, err := c.Reviews(ctxT(t), projectID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("review %s not listed: %+v", id, rs)
	return protocol.Review{}
}

func TestReviewFlow(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(100 * time.Millisecond)()
	c, p, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\nmessages:\n  enabled: true\n  auto_deliver: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	// Reviewers: one gives its verdict, one never does. Not /bin/sh
	// itself: a shell takes no first task.
	submit := cli + " review submit --verdict changes --summary 'a.txt is wrong' --finding 'fix a.txt' --learning 'run the tests first' > " + out + "/submit.txt 2>&1; sleep 30"
	profiles := testProfiles + `- id: fakereview
  cmd: /usr/bin/env
  args: ["sh", "-c", "` + submit + `"]
  model_flag: --model
- id: slowreview
  cmd: /usr/bin/env
  args: ["sh", "-c", "sleep 30"]
  model_flag: --model
`
	if err := os.WriteFile(p.Profiles(), []byte(profiles), 0o600); err != nil {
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
	ghLog := filepath.Join(out, "gh.log")
	reviewGH(t, head, ghLog)
	ref := protocol.ForgeRef{SessionID: author.ID}

	// Not from outside a reviewer: a session without a review in progress.
	runIn(t, c, author.ID, cli+" review submit --verdict approve --summary ok > "+out+"/forged.txt 2>&1")
	if b, _ := os.ReadFile(out + "/forged.txt"); !strings.Contains(string(b), "no review in progress") {
		t.Fatalf("submit from the author: %s", b)
	}
	if _, err := c.ReviewSubmit(ctx, protocol.ReviewSubmitParams{Verdict: "approve", Summary: "ok"}); !hasCode(err, apierr.ReviewNotReviewer) {
		t.Fatalf("submit from outside a session: %v", err)
	}

	// Round 1: changes asked; comment posted, the author told, the
	// reviewer and its worktree gone.
	if _, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "fakereview", Model: "--yolo"}); err == nil {
		t.Fatal("a flag as the reviewer's model")
	}
	r, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "fakereview", Model: "sonnet"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Model != "sonnet" {
		t.Fatalf("review model %q", r.Model)
	}
	// A quick reviewer may give its verdict before start returns.
	if r.Number != 12 || r.Round != 1 || r.HeadSHA != head || r.Reviewer == "" || r.Author != author.ID ||
		(r.State != protocol.ReviewRunning && r.State != protocol.ReviewChanges) {
		t.Fatalf("started: %+v", r)
	}
	deadline := time.Now().Add(10 * time.Second)
	for reviewOf(t, c, proj.ID, r.ID).State != protocol.ReviewChanges {
		if time.Now().After(deadline) {
			sub, _ := os.ReadFile(out + "/submit.txt")
			tail, _ := c.Tail(ctx, r.Reviewer, 20)
			t.Fatalf("no verdict: %+v\ncli: %s\nreviewer:\n%s", reviewOf(t, c, proj.ID, r.ID), sub, strings.Join(tail, "\n"))
		}
		time.Sleep(20 * time.Millisecond)
	}
	got := reviewOf(t, c, proj.ID, r.ID)
	if got.Summary != "a.txt is wrong" || len(got.Findings) != 1 || got.Findings[0] != "fix a.txt" ||
		len(got.Learnings) != 1 {
		sub, _ := os.ReadFile(out + "/submit.txt")
		t.Fatalf("verdict: %+v (cli: %s)", got, sub)
	}
	// The comment and the message follow the verdict. Wait for the whole
	// comment (its footer): the fake gh may still be appending it.
	waitFor(t, "the comment", func() bool {
		b, _ := os.ReadFile(ghLog)
		return strings.Contains(string(b), "pr comment") && strings.Contains(string(b), "fakereview · sonnet")
	})
	logged, _ := os.ReadFile(ghLog)
	if !strings.Contains(string(logged), "pr comment 12 -R acme/app --body ### ✋ panal review (round 1): changes requested") ||
		!strings.Contains(string(logged), "- fix a.txt") || !strings.Contains(string(logged), "fakereview · sonnet") {
		t.Fatalf("gh calls:\n%s", logged)
	}
	var ms []mailbox.Message
	waitFor(t, "the message", func() bool {
		if ms, err = c.MsgList(ctx, protocol.MsgListParams{ProjectID: proj.ID}); err != nil {
			t.Fatal(err)
		}
		return len(ms) > 0
	})
	if len(ms) != 1 || ms[0].To != author.ID || ms[0].From != r.Reviewer || !strings.Contains(ms[0].Body, "- fix a.txt") {
		t.Fatalf("messages: %+v", ms)
	}
	waitFor(t, "the reviewer closed", func() bool {
		list, err := c.Sessions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if s.ID == r.Reviewer {
				return false
			}
		}
		return true
	})
	waitFor(t, "its worktree removed", func() bool {
		wts, err := c.Worktrees(ctx, proj.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wts {
			if strings.HasPrefix(w.Branch, "review/") {
				return false
			}
		}
		return true
	})
	if st, err := c.ForgeStatus(ctx, ref); err != nil || st.Review == nil || st.Review.ID != r.ID || st.Review.Warning != "" {
		t.Fatalf("status review: %+v, %v", st.Review, err)
	}

	// Round 2, one at a time; a reviewer that ends without a verdict fails.
	r2, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "slowreview"})
	if err != nil || r2.Round != 2 {
		t.Fatalf("round 2: %+v, %v", r2, err)
	}
	if info := findSession(t, c, r2.Reviewer); info.Origin != protocol.OriginReviewer || info.Name != "review #12" || r2.State != protocol.ReviewRunning ||
		r2.Model != "" || strings.Contains(strings.Join(info.Args, " "), "--model") {
		t.Fatalf("reviewer session: %+v (%s)", info, r2.State)
	}
	if _, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: "slowreview"}); !hasCode(err, apierr.ReviewRunning) {
		t.Fatalf("a second review at once: %v", err)
	}
	if _, err := c.Kill(ctx, r2.Reviewer); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "round 2 failed", func() bool { return reviewOf(t, c, proj.ID, r2.ID).State == protocol.ReviewFailed })

	// A reviewer is not reviewed.
	if _, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{SessionID: r2.Reviewer}}); err == nil {
		t.Fatal("reviewed a reviewer")
	}
}

func TestReviewNeedsOpenPR(t *testing.T) {
	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	repo := tempRepo(t)
	gitT(t, repo, "remote", "add", "origin", "https://github.com/acme/app.git")
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	proj, err := c.ProjectAdd(ctx, repo, "app")
	if err != nil {
		t.Fatal(err)
	}
	sh, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell", Mode: protocol.ModeWorktree, Branch: "feat/y"})
	if err != nil {
		t.Fatal(err)
	}
	reviewGH(t, "", filepath.Join(t.TempDir(), "gh.log")) // its PR is feat/x's, not feat/y's
	if _, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{SessionID: sh.ID}, ProfileID: "hello"}); !hasCode(err, apierr.ReviewNoPR) {
		t.Fatalf("no PR: %v", err)
	}
}
