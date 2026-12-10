package daemon_test

import (
	"os"
	"path/filepath"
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
