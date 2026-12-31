package daemon

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
)

// Fixing (project.Review.Fix): when the reviewer asks for changes on a
// pull request no live session works on (its session ended, or someone
// opened it outside panal), a new agent session makes them. It works on
// the pull request's own branch, in the worktree its session left or in
// a new one, and pushes there; from then on it is the pull request's
// session: the next round's changes go to it, automatic reviews and
// merges follow it.

// errNoAuthor: no live session works on the pull request's branch.
var errNoAuthor = errors.New("no session is working on the branch any more")

// reviewFix starts the session that makes the changes the latest review
// of pull request p.Number asked for.
func (s *Server) reviewFix(p protocol.ReviewFixParams) (protocol.Review, error) {
	proj, err := s.projects.Get(p.ProjectID)
	if err != nil {
		return protocol.Review{}, err
	}
	// One start at a time per pull request (automatic and asked for).
	key := proj.ID + "#" + strconv.Itoa(p.Number)
	if _, busy := s.fixStart.LoadOrStore(key, true); busy {
		return protocol.Review{}, fmt.Errorf("pull request #%d is already being fixed", p.Number)
	}
	defer s.fixStart.Delete(key)
	latest := s.latestReview(proj.ID, "", p.Number)
	if latest == nil || latest.State != protocol.ReviewChanges {
		return protocol.Review{}, fmt.Errorf("the latest review of pull request #%d asked for no changes", p.Number)
	}
	if latest.Fixer != "" && s.sessionLive(latest.Fixer) {
		return protocol.Review{}, fmt.Errorf("pull request #%d is already being fixed", p.Number)
	}
	ctx, cancel := context.WithTimeout(s.bg, gitPushTO)
	defer cancel()
	t, _, pr, err := s.projectPRTarget(ctx, proj, p.Number)
	if err != nil {
		return protocol.Review{}, err
	}
	if pr.State != forge.StateOpen && pr.State != forge.StateDraft {
		return protocol.Review{}, fmt.Errorf("pull request #%d is not open", p.Number)
	}
	o := s.branchOwners(proj.ID, "")[pr.Head]
	if s.ownerLive(o) {
		return protocol.Review{}, fmt.Errorf("a session works on %s: the reviewer's changes go to it", pr.Head)
	}
	head, err := s.reviewHead(ctx, t, pr)
	if err != nil {
		return protocol.Review{}, err
	}
	prof := s.fixProfile(proj, p.ProfileID, o, *latest)
	if prof == "" {
		return protocol.Review{}, errors.New("choose the agent that makes the changes")
	}

	sp := protocol.SpawnParams{ProjectID: proj.ID, ProfileID: prof, Prompt: fixTask(*latest, pr)}
	extra := spawnExtra{origin: protocol.OriginFixer}
	if rec, err := s.wts.Get(o.worktreeID); o.worktreeID != "" && err == nil && dirExists(rec.Path) {
		sp.WorktreeID = rec.ID // where its session worked
	} else {
		sp.Mode, sp.Base = protocol.ModeWorktree, t.baseRef
		extra.on = &hostBranch{branch: pr.Head, commit: head, remote: t.remote}
	}
	info, err := s.spawnWith(sp, extra)
	if code, _, ok := apierr.Code(err); ok && code == apierr.SetupUntrusted {
		// The user has not trusted the repository's setup command: the
		// agent can run what it needs itself.
		sp.SkipSetup = true
		info, err = s.spawnWith(sp, extra)
	}
	if err != nil {
		return protocol.Review{}, err
	}
	_, _ = s.rename(protocol.RenameParams{SessionID: info.ID, Name: fmt.Sprintf("fix #%d", pr.Number)})
	got, _, err := s.reviews.update(latest.ID, func(r *reviewRec) { r.Fixer = info.ID })
	if err != nil {
		s.log.Warn("reviews.json", "err", err)
	}
	s.log.Info("review fix started", "pr", pr.Number, "round", latest.Round, "session", info.ID, "profile", prof, "worktree", info.WorktreeID)
	s.publishReview(proj.ID)
	s.projectPRForget(proj.ID)
	return got.Review, nil
}

// fixProfile is the agent that makes the changes: the one asked for, the
// project's, else the one that worked on the pull request, else its
// reviewer's.
func (s *Server) fixProfile(proj project.Project, asked string, o branchOwner, r protocol.Review) string {
	cfg := s.reviewConfig(proj)
	if prof := cmp.Or(asked, cfg.FixAgent); prof != "" {
		return prof
	}
	for _, id := range []string{o.sessionID, r.Author} {
		if sess, err := s.lookup(id); id != "" && err == nil && sess.ProfileID != "shell" {
			return sess.ProfileID
		}
	}
	for _, id := range []string{o.worktreeID, r.WorktreeID} {
		if rec, err := s.wts.Get(id); id != "" && err == nil && rec.ProfileID != "" {
			return rec.ProfileID
		}
	}
	return cmp.Or(cfg.Agent, r.ProfileID)
}

// ownerLive: a session runs on the branch, or in the worktree that had it
// (on another branch now: the reviewer's changes go to it all the same).
func (s *Server) ownerLive(o branchOwner) bool {
	return o.sessionID != "" && s.sessionLive(o.sessionID) || o.worktreeID != "" && s.liveSessionIn(o.worktreeID) != ""
}

// sessionLive: id is a session that runs (not ended, not suspended).
func (s *Server) sessionLive(id string) bool {
	sess, err := s.lookup(id)
	return err == nil && sess.Alive() && !sess.Suspended()
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// fixTask is the first task of the session that makes the changes.
func fixTask(r protocol.Review, pr *forge.PR) string {
	var b strings.Builder
	fmt.Fprintf(&b, "A reviewer asked for changes on pull request #%d %q (%s), branch %s into %s (review round %d). "+
		"No session works on it any more: make them in this folder.\n\n", pr.Number, pr.Title, pr.URL, pr.Head, pr.Base, r.Round)
	b.WriteString("Changes asked for:\n")
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	fmt.Fprintf(&b, "\nThe reviewer's summary: %s\n\n", oneLine(r.Summary, 1500))
	fmt.Fprintf(&b, "Work on branch %s: if it is not checked out, `git switch %s`; then `git pull --ff-only` to have its latest commits. "+
		"Make the changes, run the project's tests and checks, commit, and push with `git push` (to the pull request's branch; never force). "+
		"If a change asked for is wrong, do not make it: say why in a comment on the pull request. "+
		"Write in the language of the pull request. The reviewer looks at it again after your push when the project has automatic reviews.\n",
		pr.Head, pr.Head)
	return b.String()
}

// reviewAutoFix starts fixing r (the reviewer asked for changes and no
// session got them) when the project fixes by itself.
func (s *Server) reviewAutoFix(r reviewRec) {
	proj, err := s.projects.Get(r.ProjectID)
	if err != nil || s.reviewConfig(proj).Fix != project.FixAuto {
		return
	}
	if _, err := s.reviewFix(protocol.ReviewFixParams{ProjectID: proj.ID, Number: r.Number}); err != nil {
		s.log.Warn("review: automatic fix", "project", proj.Name, "pr", r.Number, "err", err)
		_, _, _ = s.reviews.update(r.ID, func(r *reviewRec) {
			r.Warning = strings.TrimPrefix(r.Warning+"; ", "; ") + "fix: " + err.Error()
		})
		s.publishReview(proj.ID)
		s.reviewNotify(proj, i18n.ReviewNotifyFixFailed, r.Number, err.Error())
		return
	}
	s.reviewNotify(proj, i18n.ReviewNotifyFixing, r.Number)
}
