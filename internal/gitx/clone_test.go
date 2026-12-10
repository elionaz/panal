package gitx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCloneURL(t *testing.T) {
	for _, c := range []struct{ in, url, name string }{
		{"elionaz/panal", "https://github.com/elionaz/panal.git", "panal"},
		{"elionaz/panal.git", "https://github.com/elionaz/panal.git", "panal"},
		{"https://github.com/elionaz/panal", "https://github.com/elionaz/panal.git", "panal"},
		{"https://github.com/elionaz/panal/tree/main/docs", "https://github.com/elionaz/panal.git", "panal"},
		{"git@github.com:elionaz/panal.git", "git@github.com:elionaz/panal.git", "panal"},
		{"ssh://git@host.example/team/app.git/", "ssh://git@host.example/team/app.git/", "app"},
		{"/srv/repos/app.git", "/srv/repos/app.git", "app"},
	} {
		url, name, err := CloneURL(c.in)
		if err != nil || url != c.url || name != c.name {
			t.Errorf("CloneURL(%q) = %q, %q, %v; want %q, %q", c.in, url, name, err, c.url, c.name)
		}
	}
	for _, bad := range []string{"", "  ", "--upload-pack=touch x", "a b/c", "https://github.com/elionaz", "/"} {
		if url, name, err := CloneURL(bad); err == nil {
			t.Errorf("CloneURL(%q) = %q, %q: want an error", bad, url, name)
		}
	}
}

func TestClone(t *testing.T) {
	src := newRepo(t)
	write(t, src, "README.md", "hello\n")
	sh(t, src, "add", "README.md")
	sh(t, src, "commit", "-qm", "first")
	parent := t.TempDir()
	dest := filepath.Join(parent, "app")
	if err := Clone(ctx(t), src, dest); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "README.md")); err != nil || string(b) != "hello\n" {
		t.Fatalf("clone README = %q, %v", b, err)
	}
	// Not over a folder with files in it.
	if err := Clone(ctx(t), src, dest); err == nil {
		t.Fatal("cloned over a folder that is not empty")
	}
	// A failed clone leaves nothing behind.
	bad := filepath.Join(parent, "nothing")
	if err := Clone(ctx(t), filepath.Join(parent, "no-such-repo"), bad); err == nil {
		t.Fatal("cloned a repository that does not exist")
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatalf("a failed clone left %s: %v", bad, err)
	}
	// The parent folder must exist.
	if err := Clone(ctx(t), src, filepath.Join(parent, "missing", "app")); err == nil {
		t.Fatal("cloned into a folder that does not exist")
	}
}
