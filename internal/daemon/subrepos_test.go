package daemon

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/forge"
)

func TestSubRepos(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"ios", "api", ".hidden", "node_modules", "docs", "android"} {
		if err := os.Mkdir(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
		if n == "docs" {
			continue // a plain folder
		}
		if out, err := exec.Command("git", "init", "-q", filepath.Join(dir, n)).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v %s", err, out)
		}
	}
	os.WriteFile(filepath.Join(dir, "README"), []byte("x"), 0o644)
	if got := subRepos(context.Background(), dir); !slices.Equal(got, []string{"android", "api", "ios"}) {
		t.Fatalf("subRepos: %v", got)
	}
	if got := subRepos(context.Background(), filepath.Join(dir, "docs")); len(got) != 0 {
		t.Fatalf("none: %v", got)
	}
}

// fakeLister answers ListPRs with its lists.
type fakeLister struct{ open, recent []forge.PR }

func (f fakeLister) ListPRs(_ context.Context, open bool, _ int) ([]forge.PR, error) {
	if open {
		return f.open, nil
	}
	return f.recent, nil
}

func (f fakeLister) PR(context.Context, int) (*forge.PR, error) { return nil, nil }

func TestListAndMergeRepos(t *testing.T) {
	at := func(h int) time.Time { return time.Date(2026, 12, 13, h, 0, 0, 0, time.UTC) }
	listers := map[string]fakeLister{
		"ios": {open: []forge.PR{{Number: 7, Head: "feat/a", UpdatedAt: at(9)}, {Number: 3, UpdatedAt: at(1)}},
			recent: []forge.PR{{Number: 2, UpdatedAt: at(2)}}},
		"api": {open: []forge.PR{{Number: 7, Head: "feat/b", UpdatedAt: at(10)}}},
	}
	repos := []projPRRepo{{name: "api"}, {name: "ios"}, {name: "web"}}
	listRepos(context.Background(), repos, func(_ context.Context, repo string) (string, string, forge.ProjectLister, error) {
		l, ok := listers[repo]
		if !ok {
			return "", "", nil, errors.New("no remote")
		}
		return "github", "gh", l, nil
	})
	if repos[2].err == nil || repos[0].err != nil || repos[1].err != nil || repos[1].kind != "github" {
		t.Fatalf("repos: %+v", repos)
	}
	if n, ok := (projPREntry{repos: repos}).openCount(); n != 3 || !ok {
		t.Fatalf("open count: %d %v", n, ok)
	}
	open, recent := mergeRepoPRs(repos)
	var got []string
	for _, rp := range open {
		got = append(got, rp.repo+"#"+rp.pr.Head)
	}
	// Both #7, each with its repository, newest first.
	if !slices.Equal(got, []string{"api#feat/b", "ios#feat/a", "ios#"}) {
		t.Fatalf("open: %v", got)
	}
	if len(recent) != 1 || recent[0].repo != "ios" || recent[0].pr.Number != 2 {
		t.Fatalf("recent: %+v", recent)
	}
	// One repository: the host's order, no label.
	one := []projPRRepo{{open: []forge.PR{{Number: 1, UpdatedAt: at(1)}, {Number: 2, UpdatedAt: at(2)}}}}
	if open, _ := mergeRepoPRs(one); open[0].pr.Number != 1 || open[0].repo != "" {
		t.Fatalf("one: %+v", open)
	}
	if _, ok := (projPREntry{repos: []projPRRepo{{err: errors.New("x")}}}).openCount(); ok {
		t.Fatal("counted a failed repository")
	}
}

func TestWithin(t *testing.T) {
	for _, c := range []struct {
		dir, path string
		want      bool
	}{
		{"/p/ios", "/p/ios", true},
		{"/p/ios", "/p/ios/sub", true},
		{"/p/ios", "/p/ios2", false},
		{"/p/ios", "/p", false},
		{"/p/ios", "/p/api", false},
	} {
		if got := within(c.dir, c.path); got != c.want {
			t.Errorf("within(%s, %s) = %v", c.dir, c.path, got)
		}
	}
}
