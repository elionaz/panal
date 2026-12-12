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

func TestReviewLearnings(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	c, p, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	approve := func(learnings ...string) string {
		cmd := cli + " review submit --verdict approve --summary ok"
		for _, l := range learnings {
			cmd += " --learning '" + l + "'"
		}
		return cmd + "; sleep 30"
	}
	if err := os.WriteFile(p.Profiles(), []byte(testProfiles+`- id: rev1
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+approve("run the tests first", "Run  the TESTS first")+`"]
- id: rev2
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+approve("keep commits small")+`"]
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
	reviewGH(t, head, filepath.Join(t.TempDir(), "gh.log"))
	ref := protocol.ForgeRef{SessionID: author.ID}
	slug := "learnings-" + proj.ID
	review := func(profile string) {
		t.Helper()
		r, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: ref, ProfileID: profile})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the verdict of "+profile, func() bool { return reviewOf(t, c, proj.ID, r.ID).State == protocol.ReviewApproved })
	}
	learnings := func(state string) []protocol.Learning {
		t.Helper()
		ls, err := c.Learnings(ctx, proj.Name, state)
		if err != nil {
			t.Fatal(err)
		}
		return ls
	}
	topic := func() string {
		t.Helper()
		tt, err := c.ShowInstruction(ctx, slug)
		if err != nil {
			return ""
		}
		return tt.Body
	}

	// Approve (the default): one pending (the same lesson twice is one).
	review("rev1")
	waitFor(t, "a pending learning", func() bool { return len(learnings(protocol.LearningPending)) == 1 })
	if topic() != "" {
		t.Fatal("a topic before anything was accepted")
	}
	first := learnings(protocol.LearningPending)[0]
	if first.Text != "run the tests first" || first.Number != 12 {
		t.Fatalf("pending: %+v", first)
	}
	// Accepted with other words: the project's topic has it, and sessions
	// of the project receive it.
	if _, err := c.LearningDecide(ctx, protocol.LearningDecideParams{ID: first.ID, Accept: true, Text: "Run go test ./... before pushing"}); err != nil {
		t.Fatal(err)
	}
	if body := topic(); !strings.Contains(body, "- Run go test ./... before pushing") {
		t.Fatalf("topic: %q", body)
	}
	in, err := c.Instructions(ctx, proj.ID)
	if err != nil || !strings.Contains(in.Composed, "Run go test ./... before pushing") {
		t.Fatalf("composed: %q, %v", in.Composed, err)
	}

	// The same lesson again is not proposed again; auto keeps a new one at once.
	mode := "auto"
	if _, err := c.UpdateProject(ctx, protocol.ProjectUpdateParams{ID: proj.ID, ReviewLearnings: &mode}); err != nil {
		t.Fatal(err)
	}
	review("rev1")
	review("rev2")
	waitFor(t, "the automatic learning", func() bool { return strings.Contains(topic(), "- keep commits small") })
	if all := learnings(""); len(all) != 2 || len(learnings(protocol.LearningPending)) != 0 {
		t.Fatalf("learnings: %+v", all)
	}

	// Removing them takes them out of the topic, and the last one the topic.
	if _, err := c.LearningDecide(ctx, protocol.LearningDecideParams{ID: first.ID, Remove: true}); err != nil {
		t.Fatal(err)
	}
	if body := topic(); strings.Contains(body, "Run go test") || !strings.Contains(body, "keep commits small") {
		t.Fatalf("topic after removing one: %q", body)
	}
	last := learnings("")[0]
	if _, err := c.LearningDecide(ctx, protocol.LearningDecideParams{ID: last.ID}); err != nil { // reject
		t.Fatal(err)
	}
	if body := topic(); body != "" {
		t.Fatalf("topic after rejecting the last: %q", body)
	}

	// Off: proposals are dropped.
	mode = "off"
	if _, err := c.UpdateProject(ctx, protocol.ProjectUpdateParams{ID: proj.ID, ReviewLearnings: &mode}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Profiles(), []byte(testProfiles+`- id: rev3
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+approve("brand new lesson")+`"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	review("rev3")
	if n := len(learnings("")); n != 1 {
		t.Fatalf("learnings with off: %d", n)
	}
}
