package daemon_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/protocol"
)

// projectGH is a fake gh for acme/app: open #12 (feat/x, an agent's),
// #20 (people/fix, alice's, at commit fix) and #21 (from a fork); #5
// merged. Calls are logged to log.
func projectGH(t *testing.T, head, fix, log string) {
	t.Helper()
	pr := func(n int, title, branch, sha, author string, fork bool) string {
		f := "false"
		if fork {
			f = "true"
		}
		return `{"number":` + strconv.Itoa(n) + `,"title":"` + title + `","state":"OPEN","url":"https://github.com/acme/app/pull/` + strconv.Itoa(n) +
			`","baseRefName":"main","headRefName":"` + branch + `","headRefOid":"` + sha + `","isCrossRepository":` + f +
			`,"author":{"login":"` + author + `"},"updatedAt":"2026-12-13T10:00:00Z","statusCheckRollup":[]}`
	}
	p12, p20, p21 := pr(12, "Add x", "feat/x", head, "me", false), pr(20, "Fix y", "people/fix", fix, "alice", false), pr(21, "Fork z", "main", "abc", "bob", true)
	dir := t.TempDir()
	script := `#!/bin/sh
echo "$*" >> '` + log + `'
case "$*" in
  "pr list"*"--head feat/x"*) echo '[` + p12 + `]' ;;
  "pr list"*"--state open"*) echo '[` + p12 + `,` + p20 + `,` + p21 + `]' ;;
  "pr list"*"--state closed"*) echo '[{"number":5,"title":"Old","state":"MERGED","url":"https://github.com/acme/app/pull/5","baseRefName":"main","headRefName":"old","headRefOid":"def","author":{"login":"me"}}]' ;;
  "pr list"*) echo '[]' ;;
  "pr view 20"*) echo '` + p20 + `' ;;
  "pr view 21"*) echo '` + p21 + `' ;;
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

func TestProjectPullRequests(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	defer daemon.SetProjectPRPoll(50 * time.Millisecond)()
	c, p, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\nmessages:\n  enabled: true\n  auto_deliver: false\n"), 0o600); err != nil {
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
	// alice's branch, as fetched from the host.
	gitT(t, repo, "switch", "-q", "-c", "people/fix")
	os.WriteFile(filepath.Join(repo, "fix.txt"), []byte("fix\n"), 0o644)
	gitT(t, repo, "add", "fix.txt")
	gitT(t, repo, "commit", "-q", "-m", "fix")
	fix := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD"))
	gitT(t, repo, "switch", "-q", "-")
	proj, err := c.ProjectAdd(ctx, repo, "app")
	if err != nil {
		t.Fatal(err)
	}
	events := eventStream(t, c, "")
	author, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat", Mode: protocol.ModeWorktree, Branch: "feat/x"})
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(gitT(t, author.WorktreePath, "rev-parse", "HEAD"))
	log := filepath.Join(t.TempDir(), "gh.log")
	projectGH(t, head, fix, log)

	// The loop tells the app how many are open (a live agent session).
	waitEvent(t, events, "the open count", func(e protocol.Event) bool {
		return e.Type == protocol.EventForgeProject && e.ProjectID == proj.ID && e.PRCount != nil && *e.PRCount == 3
	})
	res, err := c.ForgeProject(ctx, proj.ID, true)
	if err != nil || res.Unavailable != "" {
		t.Fatalf("forge.project: %+v, %v", res, err)
	}
	if len(res.Open) != 3 || len(res.Recent) != 1 || res.Recent[0].PR.Number != 5 || res.Kind != "github" {
		t.Fatalf("lists: %+v", res)
	}
	byNum := map[int]protocol.ForgeProjectItem{}
	for _, it := range res.Open {
		byNum[it.PR.Number] = it
	}
	if it := byNum[12]; it.SessionID != author.ID || it.WorktreeID == "" {
		t.Fatalf("#12 not the agent's: %+v", it)
	}
	if it := byNum[20]; it.SessionID != "" || it.PR.Author != "alice" {
		t.Fatalf("#20: %+v", it)
	}
	if it := byNum[21]; !it.PR.Fork || it.SessionID != "" {
		t.Fatalf("#21: %+v", it)
	}
	if r := res.Reviewer; r.Auto || r.Rounds != 3 || r.Learnings != "approve" || len(r.Running) != 0 {
		t.Fatalf("reviewer: %+v", r)
	}

	// alice's pull request reviewed: the verdict goes on it, nobody is messaged.
	rv, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{ProjectID: proj.ID, Number: 20}, ProfileID: "changer"})
	if err != nil {
		t.Fatal(err)
	}
	if rv.Number != 20 || rv.Branch != "people/fix" || rv.HeadSHA != fix || rv.Author != "" {
		t.Fatalf("review: %+v", rv)
	}
	waitFor(t, "the verdict", func() bool { return reviewOf(t, c, proj.ID, rv.ID).State == protocol.ReviewChanges })
	waitFor(t, "the comment", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), "pr comment 20")
	})
	if got := reviewOf(t, c, proj.ID, rv.ID); got.Warning != "" {
		t.Fatalf("warning: %q", got.Warning)
	}
	res, _ = c.ForgeProject(ctx, proj.ID, false)
	for _, it := range res.Open {
		if it.PR.Number == 20 && (it.Review == nil || it.Review.State != protocol.ReviewChanges) {
			t.Fatalf("#20's review: %+v", it.Review)
		}
	}
	// A fork's pull request is not reviewed.
	if _, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{ProjectID: proj.ID, Number: 21}, ProfileID: "changer"}); err == nil || !strings.Contains(err.Error(), "fork") {
		t.Fatalf("fork: %v", err)
	}
}
