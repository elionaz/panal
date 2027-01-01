package daemon_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/protocol"
)

// rolesGH fakes gh for one pull request, #20 on people/fix at sha, whose
// go check failed (and panal's own review status, which roles ignore).
func rolesGH(t *testing.T, sha string) {
	t.Helper()
	p20 := `{"number":20,"title":"Fix y","state":"OPEN","url":"https://github.com/acme/app/pull/20","baseRefName":"main",` +
		`"headRefName":"people/fix","headRefOid":"` + sha + `","isCrossRepository":false,"author":{"login":"alice"},` +
		`"updatedAt":"2026-12-13T10:00:00Z","statusCheckRollup":[{"__typename":"CheckRun","name":"go","status":"COMPLETED","conclusion":"FAILURE"},` +
		`{"__typename":"StatusContext","context":"panal/review","state":"SUCCESS"}]}`
	dir := t.TempDir()
	script := `#!/bin/sh
case "$*" in
  "pr list"*"--state open"*) echo '[` + p20 + `]' ;;
  "pr list"*) echo '[]' ;;
  "pr view 20"*) echo '` + p20 + `' ;;
  "repo view"*) echo '{"squashMergeAllowed":true}' ;;
  "pr comment"*|"api"*) ;;
  *) echo "fake gh: $*" >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	testExtraPath.Store(dir)
	t.Cleanup(func() { testExtraPath.Store("") })
}

const rolePollTest = 30 * time.Millisecond

func TestRoles(t *testing.T) {
	cli := panalCLI(t)
	defer daemon.SetReviewCloseDelay(50 * time.Millisecond)()
	defer daemon.SetProjectPRPoll(50 * time.Millisecond)()
	defer daemon.SetReviewPoll(time.Hour)()
	defer daemon.SetRolePoll(rolePollTest)()
	c, p, stop := startDaemon(t)
	defer stop()
	ctx := ctxLong(t) // a review, then several role sessions: over 10s under load
	if err := os.WriteFile(p.Settings(), []byte("ui:\n  language: en\nmessages:\n  enabled: true\n  auto_deliver: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	approve := cli + " review submit --verdict approve --summary ok; sleep 30"
	done := cli + " role done --summary 'fixed the build' --learning 'Run gofmt -l . before every push' --topic code; sleep 30"
	goFile := filepath.Join(t.TempDir(), "go")
	wait := "while [ ! -f " + goFile + " ]; do sleep 0.05; done; " + cli + " role done --summary 'pushed the fix'; sleep 30"
	if err := os.WriteFile(p.Profiles(), []byte(testProfiles+`- id: approver
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+approve+`"]
- id: roler
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+done+`"]
- id: waiter
  cmd: /usr/bin/env
  args: ["sh", "-c", "`+wait+`"]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := tempRepo(t)
	gitT(t, repo, "remote", "add", "origin", "https://github.com/acme/app.git")
	gitT(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitT(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	gitT(t, repo, "switch", "-q", "-c", "people/fix")
	os.WriteFile(filepath.Join(repo, "fix.txt"), []byte("fix\n"), 0o644)
	gitT(t, repo, "add", "fix.txt")
	gitT(t, repo, "commit", "-q", "-m", "fix")
	fix := strings.TrimSpace(gitT(t, repo, "rev-parse", "HEAD"))
	gitT(t, repo, "switch", "-q", "-")
	if err := os.WriteFile(filepath.Join(repo, ".panal.yaml"), []byte(`roles:
  - name: ci-fixer
    on: ci-failed
    agent: roler
    task: Fix the build.
    attempts: 1
  - name: greeter
    on: pr-opened
    agent: roler
    task: Say hello.
  - name: broken
    on: whenever
    task: x
`), 0o644); err != nil {
		t.Fatal(err)
	}
	proj, err := c.ProjectAdd(ctx, repo, "app")
	if err != nil {
		t.Fatal(err)
	}
	rolesGH(t, fix)
	// panal's pull request: it reviewed it.
	rv, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{ProjectID: proj.ID, Number: 20}, ProfileID: "approver"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approval", func() bool { return reviewOf(t, c, proj.ID, rv.ID).State == protocol.ReviewApproved })

	// Not trusted: nothing runs.
	r, err := c.Roles(ctx, "app")
	if err != nil {
		t.Fatal(err)
	}
	if r.Trusted || len(r.Roles) != 2 || len(r.Errors) != 1 || !strings.Contains(r.Errors[0], "broken") {
		t.Fatalf("roles: %+v", r)
	}
	time.Sleep(300 * time.Millisecond)
	if r, _ := c.Roles(ctx, "app"); len(r.Runs) != 0 {
		t.Fatalf("ran untrusted: %+v", r.Runs)
	}

	// Trusted: the CI fixer starts in a session of its own (no live
	// session works on #20), reports, and proposes its learning. The
	// greeter does not run: #20 was open before the roles were trusted.
	if _, err := c.RoleTrust(ctx, "app"); err != nil {
		t.Fatal(err)
	}
	var run protocol.RoleRun
	waitFor(t, "the ci-fixer's run", func() bool {
		r, _ := c.Roles(ctx, "app")
		for _, x := range r.Runs {
			if x.Role == "ci-fixer" && x.State == protocol.RoleRunDone {
				run = x
				return true
			}
		}
		return false
	})
	if !run.Own || run.Number != 20 || run.Key != fix || run.Summary != "fixed the build" || run.Topic != protocol.TopicCode {
		t.Fatalf("run: %+v", run)
	}
	sess := findSession(t, c, run.SessionID)
	if sess.Name != "ci-fixer #20" || sess.Origin != protocol.OriginRole || sess.ProfileID != "roler" {
		t.Fatalf("role session: %+v", sess)
	}
	if b := strings.TrimSpace(gitT(t, sess.WorktreePath, "rev-parse", "--abbrev-ref", "HEAD")); b != "people/fix" {
		t.Fatalf("branch %q", b)
	}
	ls, err := c.Learnings(ctx, proj.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 1 || ls[0].Role != "ci-fixer" || ls[0].Topic != protocol.TopicCode || ls[0].State != protocol.LearningPending {
		t.Fatalf("learnings: %+v", ls)
	}
	waitFor(t, "the role session closed", func() bool { return findSession(t, c, run.SessionID).State == "exited" })

	// Its one attempt is used, but it did its task at this commit (the
	// check still failing is not its moment coming again): not given up,
	// and no second run.
	item := func() protocol.ForgeProjectItem {
		res, err := c.ForgeProject(ctx, proj.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range res.Open {
			if it.PR.Number == 20 {
				return it
			}
		}
		t.Fatal("no #20")
		return protocol.ForgeProjectItem{}
	}
	ciFixer := func() protocol.ItemRole {
		for _, ir := range item().Roles {
			if ir.Name == "ci-fixer" {
				return ir
			}
		}
		t.Fatal("no ci-fixer on #20")
		return protocol.ItemRole{}
	}
	if ir := ciFixer(); ir.GaveUp || ir.Used != 1 || ir.State != protocol.RoleRunDone {
		t.Fatalf("after its task: %+v", ir)
	}
	if r, _ := c.Roles(ctx, "app"); len(r.Runs) != 1 {
		t.Fatalf("runs: %+v", r.Runs)
	}

	// A live session now works in the pull request's worktree: after a
	// retry, the task goes to it as a message, no second agent.
	owner, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat", WorktreeID: sess.WorktreeID})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RoleRetry(ctx, protocol.RoleRetryParams{ProjectID: "app", Number: 20, Role: "ci-fixer"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the task as a message", func() bool {
		r, _ := c.Roles(ctx, "app")
		return len(r.Runs) == 2 && r.Runs[0].State == protocol.RoleRunRunning && r.Runs[0].SessionID == owner.ID && !r.Runs[0].Own
	})
	msgs, err := c.MsgList(ctx, protocol.MsgListParams{SessionID: owner.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].From != "panal" || !strings.Contains(msgs[0].Body, "Fix the build.") || !strings.Contains(msgs[0].Body, "panal role done") {
		t.Fatalf("messages: %+v", msgs)
	}
	// Nobody else can report it.
	if _, err := c.RoleDone(ctx, protocol.RoleDoneParams{Summary: "x"}); err == nil {
		t.Fatal("done from outside a session")
	}
	// The session that got it goes without reporting: the run ends
	// (failed), its attempt is used on an unhandled moment, it gave up.
	if _, err := c.Kill(ctx, owner.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "gave up", func() bool { ir := ciFixer(); return ir.GaveUp && ir.Used == 1 })
	if r := mustRoles(t, c); len(r) != 2 || r[0].State != protocol.RoleRunFailed || !strings.Contains(r[0].Error, "without reporting") {
		t.Fatalf("runs after the session went: %+v", r)
	}

	// Again, to a session that pushes before it reports: the head moves
	// (its push) and panal sees it before the report, which still lands.
	waiter, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "waiter", WorktreeID: sess.WorktreeID})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RoleRetry(ctx, protocol.RoleRetryParams{ProjectID: "app", Number: 20, Role: "ci-fixer"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the task to the waiter", func() bool {
		r := mustRoles(t, c)
		return len(r) > 0 && r[0].State == protocol.RoleRunRunning && r[0].SessionID == waiter.ID
	})
	pushed := strings.Repeat("b", 40)
	rolesGH(t, pushed)
	waitFor(t, "the new head", func() bool { return item().PR.HeadSHA == pushed })
	time.Sleep(20 * rolePollTest) // ticks that see the new head
	if r := mustRoles(t, c); r[0].State != protocol.RoleRunRunning {
		t.Fatalf("the head moved, the run ended: %+v", r[0])
	}
	if err := os.WriteFile(goFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the waiter's report", func() bool {
		r := mustRoles(t, c)
		return r[0].State == protocol.RoleRunDone && r[0].Summary == "pushed the fix" && r[0].SessionID == waiter.ID
	})
	// The check fails at the new head too: that moment is not handled and
	// its one attempt is used, so now it gave up.
	waitFor(t, "gave up at the new head", func() bool { ir := ciFixer(); return ir.GaveUp && ir.Used == 1 })
	for _, r := range mustRoles(t, c) {
		if r.Role == "greeter" {
			t.Fatalf("the greeter ran: %+v", r)
		}
	}
}

func mustRoles(t *testing.T, c interface {
	Roles(ctx context.Context, id string) (protocol.ProjectRoles, error)
}) []protocol.RoleRun {
	t.Helper()
	r, err := c.Roles(ctxLong(t), "app")
	if err != nil {
		t.Fatal(err)
	}
	return r.Runs
}
