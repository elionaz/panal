package gitx

import (
	"path/filepath"
	"strings"
	"testing"
)

// A worktree on a branch of the host: created at its commit, or the local
// branch moved forward to it; never back, never one checked out elsewhere.
func TestAddWorktreeOn(t *testing.T) {
	repo := newRepo(t)
	base := sh(t, repo, "rev-parse", "HEAD")
	sh(t, repo, "switch", "-q", "-c", "pr")
	write(t, repo, "a.txt", "changed\n")
	sh(t, repo, "commit", "-q", "-am", "pr")
	head := sh(t, repo, "rev-parse", "HEAD")
	sh(t, repo, "switch", "-q", "main")
	sh(t, repo, "branch", "-D", "pr")
	root := t.TempDir()

	// No local branch: made at the commit, pushing to origin.
	one := filepath.Join(root, "one")
	if err := AddWorktreeOn(ctx(t), repo, one, "pr", head, "origin"); err != nil {
		t.Fatal(err)
	}
	if b, h := sh(t, one, "rev-parse", "--abbrev-ref", "HEAD"), sh(t, one, "rev-parse", "HEAD"); b != "pr" || h != head {
		t.Fatalf("one: %s at %s", b, h)
	}
	if r, m := sh(t, repo, "config", "branch.pr.remote"), sh(t, repo, "config", "branch.pr.merge"); r != "origin" || m != "refs/heads/pr" {
		t.Fatalf("upstream %s %s", r, m)
	}
	// Checked out there: refused elsewhere.
	if err := AddWorktreeOn(ctx(t), repo, filepath.Join(root, "two"), "pr", head, "origin"); err == nil || !strings.Contains(err.Error(), "checked out") {
		t.Fatalf("second worktree: %v", err)
	}
	sh(t, repo, "worktree", "remove", one)

	// Behind the commit: moved forward.
	sh(t, repo, "branch", "-f", "pr", base)
	three := filepath.Join(root, "three")
	if err := AddWorktreeOn(ctx(t), repo, three, "pr", head, "origin"); err != nil {
		t.Fatal(err)
	}
	if h := sh(t, three, "rev-parse", "HEAD"); h != head {
		t.Fatalf("three at %s", h)
	}
	// Ahead of it (local commits the host lacks): refused, kept.
	write(t, three, "b.txt", "local\n")
	sh(t, three, "commit", "-q", "-am", "local")
	local := sh(t, three, "rev-parse", "HEAD")
	sh(t, repo, "worktree", "remove", three)
	if err := AddWorktreeOn(ctx(t), repo, filepath.Join(root, "four"), "pr", head, "origin"); err == nil || !strings.Contains(err.Error(), "commits the pull request does not") {
		t.Fatalf("ahead: %v", err)
	}
	if h := sh(t, repo, "rev-parse", "pr"); h != local {
		t.Fatalf("local branch moved to %s", h)
	}
}
