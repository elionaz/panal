package daemon

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/repoconfig"
	"github.com/elionaz/panal/internal/worktree"
)

// A worktree's teardown: .panal.yaml's worktree.teardown, the counterpart
// of setup (drop the database setup created, stop its containers…). It
// runs in the worktree right before panal removes it (worktree.remove and
// remove-merged; not when a session that failed to start takes its new
// worktree back, nor for the worktrees of panal's reviewers and roles,
// which skip setup). Trusted like setup, per exact command. It runs
// without a terminal, in the user's login shell, limited to teardownTO; a
// failure is reported but doesn't keep the worktree.

// teardownTO bounds a teardown run.
var teardownTO = 60 * time.Second

// teardownOutMax is how much of a failed teardown's output is reported.
const teardownOutMax = 600

// teardownPlan is what removing rec runs: cmd ("" nothing), and the
// command the repository asks for whether or not it will run (for the
// dry run).
type teardownPlan struct {
	cmd     string
	asked   string
	trusted bool
	file    string
	bad     string // the configuration could not be read (dry run)
}

// planTeardown reads rec's repository configuration and decides its
// teardown: trust trusts the command now, skip leaves it out. Without
// either, an untrusted command refuses (teardown_untrusted) unless dry.
func (s *Server) planTeardown(rec worktree.Record, trust, skip, dry bool) (teardownPlan, error) {
	var pl teardownPlan
	if rec.Repo == "" || skip && !dry {
		return pl, nil // skipped: the file isn't even read
	}
	cfg, err := repoconfig.Load(rec.Repo)
	if err != nil {
		// Can't tell whether it asks for a teardown: the user decides to
		// remove without one.
		if dry {
			pl.bad, pl.file = err.Error(), cfg.Path
			return pl, nil
		}
		return pl, apierr.New(apierr.TeardownUnreadable, map[string]any{"repo": rec.Repo, "err": err.Error()},
			"the repository's configuration can't be read, so its worktree teardown can't run: %v; remove the worktree without it (--no-teardown)", err)
	}
	pl.asked, pl.file = cfg.Worktree.Teardown, cfg.Path
	if pl.asked == "" {
		return pl, nil
	}
	pl.trusted = s.trust.AllowedTeardown(rec.Repo, pl.asked)
	switch {
	case dry:
	case trust:
		if !pl.trusted {
			if err := s.trust.AllowTeardown(rec.Repo, pl.asked); err != nil {
				return pl, err
			}
			s.log.Info("worktree teardown trusted", "repo", rec.Repo, "command", pl.asked)
			pl.trusted = true
		}
		pl.cmd = pl.asked
	case pl.trusted:
		pl.cmd = pl.asked
	default:
		return pl, apierr.New(apierr.TeardownUntrusted, map[string]any{"repo": rec.Repo, "file": pl.file, "command": pl.asked},
			"%s asks to run %q before a worktree is removed: trust it (--trust-teardown) or remove the worktree without it (--no-teardown)",
			pl.file, pl.asked)
	}
	return pl, nil
}

// info is the plan for a dry run's answer (nil when nothing is asked).
func (pl teardownPlan) info() *protocol.TeardownInfo {
	if pl.bad != "" {
		return &protocol.TeardownInfo{File: pl.file, Error: pl.bad}
	}
	if pl.asked == "" {
		return nil
	}
	return &protocol.TeardownInfo{Command: pl.asked, Trusted: pl.trusted, File: pl.file}
}

// runTeardown runs cmd in rec's worktree; the error carries the exit and
// the end of its output.
func (s *Server) runTeardown(rec worktree.Record, cmd string) error {
	ctx, cancel := context.WithTimeout(s.bg, teardownTO)
	defer cancel()
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	c := exec.CommandContext(ctx, shell, "-lc", cmd)
	c.Dir = recCwd(rec)
	c.Env = append(os.Environ(), "PANAL_WORKTREE_ID="+rec.ID, "PANAL_WORKTREE="+rec.Path, "PANAL_BRANCH="+rec.Branch)
	// Its own process group, killed as a whole on timeout (a server it
	// started would keep the output open).
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		if err := syscall.Kill(-c.Process.Pid, syscall.SIGKILL); err != nil {
			return c.Process.Kill()
		}
		return nil
	}
	c.WaitDelay = 2 * time.Second
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	start := time.Now()
	err := c.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // it exited 0, something it started still holds its output
	}
	if err == nil {
		s.log.Info("worktree teardown", "id", rec.ID, "command", cmd, "took", time.Since(start).Round(time.Millisecond))
		return nil
	}
	tail := strings.TrimSpace(out.String())
	if len(tail) > teardownOutMax {
		tail = "…" + tail[len(tail)-teardownOutMax:]
	}
	var why string
	var ee *exec.ExitError
	switch {
	case ctx.Err() != nil:
		why = fmt.Sprintf("took longer than %s", teardownTO)
	case errors.As(err, &ee):
		why = fmt.Sprintf("exit %d", ee.ExitCode())
	default:
		why = err.Error()
	}
	s.log.Warn("worktree teardown failed", "id", rec.ID, "command", cmd, "why", why, "output", tail)
	if tail != "" {
		return fmt.Errorf("%s: %s", why, tail)
	}
	return errors.New(why)
}
