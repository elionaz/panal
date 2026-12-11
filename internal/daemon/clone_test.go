package daemon_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/protocol"
)

func TestProjectClone(t *testing.T) {
	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	src := tempRepo(t)
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := c.ProjectClone(ctx, protocol.ProjectCloneParams{Repo: src, Dir: parent})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(parent, filepath.Base(src))
	if p.Path != want || p.Name != filepath.Base(src) {
		t.Fatalf("cloned project = %+v, want it at %s", p, want)
	}
	if _, err := os.Stat(filepath.Join(want, ".git")); err != nil {
		t.Fatalf("no clone at %s: %v", want, err)
	}
	if ps, _ := c.ProjectList(ctx); len(ps) != 1 || ps[0].ID != p.ID {
		t.Fatalf("projects = %+v", ps)
	}
	// Again: the folder is taken now.
	if _, err := c.ProjectClone(ctx, protocol.ProjectCloneParams{Repo: src, Dir: parent}); err == nil {
		t.Fatal("cloned over the first clone")
	}
	if _, err := c.ProjectClone(ctx, protocol.ProjectCloneParams{Repo: src, Dir: "relative"}); err == nil {
		t.Fatal("cloned into a relative folder")
	}
}

func TestBotCannotClone(t *testing.T) {
	armed, origin := armedBot()
	c, _ := botDaemon(t, origin)
	armed.Store(true)
	_, err := c.ProjectClone(ctxT(t), protocol.ProjectCloneParams{Repo: "elionaz/panal", Dir: t.TempDir()})
	if code, _, _ := apierr.Code(err); code != apierr.BotForbidden {
		t.Fatalf("Grok Bot cloned: %v (code %q)", err, code)
	}
}

func TestProjectCreate(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	// gh records its arguments; it fails for a repository named "taken".
	bin := t.TempDir()
	argsFile := filepath.Join(bin, "args")
	script := `#!/bin/sh
echo "$*" >> "` + argsFile + `"
case "$3" in
  taken) echo "GraphQL: Name already exists on this account (createRepository)" >&2; exit 1 ;;
esac
echo "https://github.com/me/$3"
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	testExtraPath.Store(bin)
	t.Cleanup(func() { testExtraPath.Store("") })

	c, _, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// Local only: gh is not run.
	r, err := c.ProjectCreate(ctx, protocol.ProjectCreateParams{Name: "notes", Dir: parent})
	if err != nil {
		t.Fatal(err)
	}
	if r.Project.Path != filepath.Join(parent, "notes") || r.Project.Name != "notes" || r.GitHubURL != "" || r.GitHubError != "" {
		t.Fatalf("local project = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(parent, "notes", ".git")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(argsFile); err == nil {
		t.Fatal("gh ran for a local project")
	}

	// With GitHub: private unless asked.
	r, err = c.ProjectCreate(ctx, protocol.ProjectCreateParams{Name: "app", Dir: parent, GitHub: true})
	if err != nil || r.GitHubURL != "https://github.com/me/app" || r.GitHubError != "" {
		t.Fatalf("github project = %+v, %v", r, err)
	}
	r, err = c.ProjectCreate(ctx, protocol.ProjectCreateParams{Name: "site", Dir: parent, GitHub: true, Public: true})
	if err != nil || r.GitHubError != "" {
		t.Fatalf("public project = %+v, %v", r, err)
	}
	b, _ := os.ReadFile(argsFile)
	calls := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(calls) != 2 || calls[0] != "repo create app --private --source . --remote origin --push" ||
		calls[1] != "repo create site --public --source . --remote origin --push" {
		t.Fatalf("gh calls = %q", calls)
	}

	// GitHub refuses: the local project stays, and says why.
	r, err = c.ProjectCreate(ctx, protocol.ProjectCreateParams{Name: "taken", Dir: parent, GitHub: true})
	if err != nil || r.Project.ID == "" || !strings.Contains(r.GitHubError, "already exists") {
		t.Fatalf("github refused = %+v, %v", r, err)
	}
	if ps, _ := c.ProjectList(ctx); len(ps) != 4 {
		t.Fatalf("projects = %+v", ps)
	}

	for _, bad := range []protocol.ProjectCreateParams{
		{Name: "notes", Dir: parent}, // taken folder
		{Name: "../x", Dir: parent},
		{Name: "x", Dir: "relative"},
	} {
		if _, err := c.ProjectCreate(ctx, bad); err == nil {
			t.Errorf("created %+v", bad)
		}
	}
}

func TestBotCannotCreateProject(t *testing.T) {
	armed, origin := armedBot()
	c, _ := botDaemon(t, origin)
	armed.Store(true)
	_, err := c.ProjectCreate(ctxT(t), protocol.ProjectCreateParams{Name: "x", Dir: t.TempDir()})
	if code, _, _ := apierr.Code(err); code != apierr.BotForbidden {
		t.Fatalf("Grok Bot created a project: %v (code %q)", err, code)
	}
}
