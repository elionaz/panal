package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setIdentity(t *testing.T) {
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
}

func TestFolderName(t *testing.T) {
	if n, err := FolderName("  my-app "); err != nil || n != "my-app" {
		t.Fatalf("FolderName = %q, %v", n, err)
	}
	for _, bad := range []string{"", " ", ".", "..", "-rf", "a/b", `a\b`, "a\nb", strings.Repeat("x", 201)} {
		if _, err := FolderName(bad); err == nil {
			t.Errorf("FolderName(%q): want an error", bad)
		}
	}
}

func TestInit(t *testing.T) {
	setIdentity(t)
	parent := canon(t.TempDir())
	dir := filepath.Join(parent, "app")
	if err := Init(ctx(t), dir, "app"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "README.md")); err != nil || string(b) != "# app\n" {
		t.Fatalf("README = %q, %v", b, err)
	}
	if br := sh(t, dir, "branch", "--show-current"); br != "main" {
		t.Fatalf("branch = %q", br)
	}
	if n := sh(t, dir, "rev-list", "--count", "HEAD"); n != "1" {
		t.Fatalf("commits = %q", n)
	}
	if err := Init(ctx(t), dir, "app"); err == nil {
		t.Fatal("made a repository over a folder that is not empty")
	}
	// An empty folder that exists is fine.
	empty := filepath.Join(parent, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Init(ctx(t), empty, "empty"); err != nil {
		t.Fatal(err)
	}
	if err := Init(ctx(t), filepath.Join(parent, "missing", "app"), "app"); err == nil {
		t.Fatal("made a repository in a folder that does not exist")
	}
}

func TestInitWithoutIdentity(t *testing.T) {
	// Only the (empty) config counts: git does not guess an identity.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.useConfigOnly")
	t.Setenv("GIT_CONFIG_VALUE_0", "true")
	dir := filepath.Join(canon(t.TempDir()), "app")
	err := Init(ctx(t), dir, "app")
	if err == nil || !strings.Contains(err.Error(), "user.email") {
		t.Fatalf("Init without an identity: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("a failed Init left %s: %v", dir, err)
	}
}
