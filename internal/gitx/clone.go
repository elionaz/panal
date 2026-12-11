package gitx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ghShorthand is "owner/repo" (GitHub's own form, as gh repo clone takes).
var ghShorthand = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})/[A-Za-z0-9._-]+$`)

// CloneURL is the URL git clones for what the user typed: "owner/repo"
// is a GitHub repository (https), a github.com page URL drops its extra
// path (/tree/main…), anything else (https, ssh, git@host:path, a local
// path) goes to git as is. name is the folder the repository goes in.
func CloneURL(src string) (url, name string, err error) {
	src = strings.TrimSpace(src)
	if src == "" {
		return "", "", errors.New("say which repository to clone (owner/repo or its URL)")
	}
	if strings.HasPrefix(src, "-") || strings.ContainsAny(src, " \t\r\n") {
		return "", "", fmt.Errorf("%q is not a repository URL", src)
	}
	switch {
	case ghShorthand.MatchString(src) && !strings.HasPrefix(src, "."):
		url = "https://github.com/" + strings.TrimSuffix(src, ".git") + ".git"
	case strings.HasPrefix(src, "https://github.com/") || strings.HasPrefix(src, "http://github.com/"):
		parts := strings.Split(strings.Trim(strings.TrimPrefix(strings.TrimPrefix(src, "http://"), "https://"), "/"), "/")
		if len(parts) < 3 || parts[1] == "" || parts[2] == "" {
			return "", "", fmt.Errorf("%q does not name a repository (github.com/owner/repo)", src)
		}
		url = "https://github.com/" + parts[1] + "/" + strings.TrimSuffix(parts[2], ".git") + ".git"
	default:
		url = src
	}
	name = strings.TrimSuffix(strings.TrimRight(url, "/"), ".git")
	if i := strings.LastIndexAny(name, "/:"); i >= 0 {
		name = name[i+1:]
	}
	if name == "" || name == "." || name == ".." {
		return "", "", fmt.Errorf("cannot tell the repository's name from %q", src)
	}
	return url, name, nil
}

// Clone runs `git clone url dest` without ever prompting: a missing
// credential, an unknown ssh host or a stalled transfer fail instead of
// waiting. dest must not exist, or be an empty folder; on failure git
// removes what it created.
func Clone(ctx context.Context, url, dest string) error {
	if ents, err := os.ReadDir(dest); err == nil && len(ents) > 0 {
		return fmt.Errorf("%s already exists and is not empty: pick another folder, or add it as a project", dest)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	parent := filepath.Dir(dest)
	if st, err := os.Stat(parent); err != nil || !st.IsDir() {
		return fmt.Errorf("the folder %s does not exist", parent)
	}
	env := []string{"GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never"}
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
		env = append(env, "GIT_SSH_COMMAND="+sshPushCommand)
	}
	_, _, err := run(ctx, parent, runOpts{write: true, env: env},
		"-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime=60",
		"clone", "--quiet", "--", url, dest)
	if err != nil {
		var ge *Error
		if errors.As(err, &ge) && strings.TrimSpace(ge.Stderr) != "" {
			return fmt.Errorf("cloning %s failed: %s", url, strings.TrimSpace(ge.Stderr))
		}
		return fmt.Errorf("cloning %s failed: %w", url, err)
	}
	return nil
}
