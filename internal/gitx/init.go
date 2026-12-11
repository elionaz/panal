package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FolderName checks name is one folder's name (a new project's).
func FolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", errors.New("give the project a name")
	case name == "." || name == ".." || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "/\\\x00") ||
		strings.ContainsFunc(name, func(r rune) bool { return r < ' ' }):
		return "", fmt.Errorf("%q cannot be a folder name", name)
	case len(name) > 200:
		return "", errors.New("the name is too long for a folder")
	}
	return name, nil
}

// Init makes dir a new repository on main with a first commit (a README),
// so worktrees can branch from it. dir must not exist, or be an empty
// folder; on failure what Init made is removed.
func Init(ctx context.Context, dir, title string) (err error) {
	if ents, err := os.ReadDir(dir); err == nil && len(ents) > 0 {
		return fmt.Errorf("%s already exists and is not empty: pick another name, or add it as a project", dir)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(dir)
	if st, err := os.Stat(parent); err != nil || !st.IsDir() {
		return fmt.Errorf("the folder %s does not exist", parent)
	}
	_, statErr := os.Stat(dir)
	made := errors.Is(statErr, os.ErrNotExist)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	defer func() {
		if err == nil {
			return
		}
		if made {
			os.RemoveAll(dir)
		} else {
			os.RemoveAll(filepath.Join(dir, ".git"))
			os.Remove(filepath.Join(dir, "README.md"))
		}
	}()
	if _, err := git(ctx, dir, "init", "--quiet", "-b", "main"); err != nil {
		return fmt.Errorf("git init: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# "+title+"\n"), 0o644); err != nil {
		return err
	}
	if _, _, err := run(ctx, dir, runOpts{write: true}, "add", "--", "README.md"); err != nil {
		return fmt.Errorf("git add: %w", err)
	}
	if _, _, err := run(ctx, dir, runOpts{write: true}, "commit", "--quiet", "-m", "Initial commit"); err != nil {
		var ge *Error
		if errors.As(err, &ge) && strings.Contains(ge.Stderr, "tell me who you are") {
			return errors.New("git does not know who you are: run git config --global user.name \"Your Name\" and git config --global user.email you@example.com, then try again")
		}
		return fmt.Errorf("the first commit failed: %w", err)
	}
	return nil
}
