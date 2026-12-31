package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/protocol"
)

// Blocking merges (project.Review.Block): each review sets a commit
// status, panal/review, on the commit it looked at (pending while it
// runs, then success, failure or error), so the host shows it with the
// checks and a branch protection that requires it blocks the merge until
// the reviewer approves the latest commit; and panal itself does not
// merge without that approval unless told to (forge.merge Force).

// statusLock keeps the statuses of a commit in order.
type statusLock struct{ mu sync.Mutex }

// reviewStatus sets the commit status of review id, as it is now, when
// its project blocks merges. Called after each change of the review (in
// any order, from goroutines): each call sets the current state unless it
// was the last one set, so a quick verdict is never followed by a stale
// "pending". panal/review is one status per commit, so only the newest
// review of the commit sets it, and the calls for one commit run one at a
// time: an older review (one retried at start, a slow call) never lands
// over a newer verdict. A failure is logged and kept as the review's
// warning.
func (s *Server) reviewStatus(id string) {
	byID := func(r reviewRec) bool { return r.ID == id }
	r, ok := s.reviews.find(byID)
	if !ok || r.HeadSHA == "" {
		return
	}
	v, _ := s.reviewSent.LoadOrStore(r.ProjectID+"@"+r.HeadSHA, &statusLock{})
	lock := v.(*statusLock)
	lock.mu.Lock()
	defer lock.mu.Unlock()
	if r, ok = s.reviews.find(byID); !ok {
		return
	}
	newest, _ := s.reviews.find(func(x reviewRec) bool { return x.ProjectID == r.ProjectID && x.HeadSHA == r.HeadSHA })
	if newest.ID != r.ID {
		// Superseded: nothing of it to set, now or at start.
		if r.HostStatus != "" {
			if _, _, err := s.reviews.update(r.ID, func(x *reviewRec) { x.HostStatus = "" }); err != nil {
				s.log.Warn("reviews.json", "err", err)
			}
		}
		return
	}
	proj, err := s.projects.Get(r.ProjectID)
	if err != nil || !s.reviewConfig(proj).Block {
		return
	}
	l := s.lang()
	var state, desc string
	switch r.State {
	case protocol.ReviewRunning:
		state, desc = forge.StatusPending, i18n.T(l, i18n.ReviewStatusPending, r.Round)
	case protocol.ReviewApproved:
		state, desc = forge.StatusSuccess, i18n.T(l, i18n.ReviewStatusApproved, r.Round)
	case protocol.ReviewChanges:
		state, desc = forge.StatusFailure, i18n.T(l, i18n.ReviewStatusChanges, r.Round, len(r.Findings))
	default:
		state, desc = forge.StatusError, i18n.T(l, i18n.ReviewStatusFailed, r.Round)
	}
	if state == r.HostStatus {
		return
	}
	f, err := forge.For(r.RemoteURL, r.Dir, s.cfg.SearchPath())
	if err != nil {
		return
	}
	ss, ok := f.(forge.StatusSetter)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(s.bg, gitPushTO)
	defer cancel()
	if err := ss.SetStatus(ctx, r.HeadSHA, state, desc, r.URL); err != nil {
		s.log.Warn("review status", "pr", r.Number, "state", state, "err", err)
		_, _, _ = s.reviews.update(r.ID, func(x *reviewRec) {
			x.Warning = joinWarn(x.Warning, "commit status: "+err.Error())
		})
		s.publishReview(r.ProjectID)
		return
	}
	if _, _, err := s.reviews.update(r.ID, func(x *reviewRec) { x.HostStatus = state }); err != nil {
		s.log.Warn("reviews.json", "err", err)
	}
}

// mergeGate checks a merge of the project's own repository that p does
// not force against the reviewer's approval when the project blocks
// merges; sha is the approved commit the merge is pinned to ("" when not
// checked).
func (s *Server) mergeGate(ctx context.Context, p protocol.ForgeMergeParams, t forgeTarget, f forge.Forge) (string, error) {
	if p.Force {
		return "", nil
	}
	projectID := s.refProject(p.ForgeRef)
	if projectID == "" {
		return "", nil
	}
	proj, err := s.projects.Get(projectID)
	if err != nil || !s.reviewConfig(proj).Block {
		return "", nil
	}
	own, err := ownRepo(ctx, proj.Path, t.remoteURL)
	if err != nil {
		return "", fmt.Errorf("cannot check the reviewer's approval: %w", err)
	}
	if !own {
		return "", nil
	}
	pr, err := f.Status(ctx, t.branch)
	if err != nil {
		return "", err
	}
	if pr == nil || pr.Number != p.Number {
		return "", errors.New("the pull request is not this branch's any more: reload and try again")
	}
	if err := s.mergeAllowed(projectID, pr); err != nil {
		return "", err
	}
	return pr.HeadSHA, nil // nothing pushed since the approval
}

// ownRepo: remoteURL is the project's own repository (one of the remotes
// of its folder dir), the one panal reviews; not one in a subfolder, which
// no review would ever approve. An error (git failed) is not a no: the
// merge gate fails closed.
func ownRepo(ctx context.Context, dir, remoteURL string) (bool, error) {
	b, ok := gitx.RemoteOf(remoteURL)
	if !ok {
		return false, fmt.Errorf("cannot tell the repository of %s", remoteURL)
	}
	if !underGit(dir) {
		return false, nil // the project's folder holds repositories in subfolders
	}
	urls, err := gitx.RemoteURLs(ctx, dir)
	if err != nil {
		return false, err
	}
	for _, u := range urls {
		if a, ok := gitx.RemoteOf(u); ok && strings.EqualFold(a.Host, b.Host) && strings.EqualFold(a.Path, b.Path) {
			return true, nil
		}
	}
	return false, nil
}

// forgeRequireReview makes panal/review a required check of the default
// branch of the project's origin, so the host refuses merging what the
// reviewer has not approved from anywhere (its web page, gh, an agent).
// Only GitHub; the branch must already be protected with required checks.
func (s *Server) forgeRequireReview(p protocol.ForgeRequireReviewParams) (protocol.ForgeRequireReview, error) {
	proj, err := s.projects.Get(p.ProjectID)
	if err != nil {
		return protocol.ForgeRequireReview{}, err
	}
	ctx, cancel := context.WithTimeout(s.bg, gitPushTO)
	defer cancel()
	if !gitx.IsRepo(ctx, proj.Path) {
		return protocol.ForgeRequireReview{}, apierr.New(apierr.NotARepo, map[string]any{"dir": proj.Path}, "%s is not a git repository", proj.Path)
	}
	url, err := gitx.RemoteURL(ctx, proj.Path, "origin")
	if err != nil {
		return protocol.ForgeRequireReview{}, err
	}
	f, err := forge.For(strings.TrimSpace(url), proj.Path, s.cfg.SearchPath())
	if err != nil {
		return protocol.ForgeRequireReview{}, err
	}
	rq, ok := f.(forge.CheckRequirer)
	if !ok {
		return protocol.ForgeRequireReview{}, errors.New("required checks are set from panal only on GitHub: on GitLab, turn on Settings → Merge requests → Pipelines must succeed")
	}
	branch := gitx.RemoteDefaultBranch(ctx, proj.Path, "origin")
	if branch == "" {
		return protocol.ForgeRequireReview{}, errors.New("origin's default branch is unknown: run git remote set-head origin --auto")
	}
	added, err := rq.RequireCheck(ctx, branch, forge.StatusContext)
	if err != nil {
		return protocol.ForgeRequireReview{}, err
	}
	s.log.Info("review: required check", "project", proj.Name, "branch", branch, "added", added)
	return protocol.ForgeRequireReview{Branch: branch, Added: added}, nil
}

// mergeAllowed refuses (apierr.ReviewBlocksMerge) merging pull request
// pr of projectID when the project blocks merges and the reviewer has not
// approved its latest commit.
func (s *Server) mergeAllowed(projectID string, pr *forge.PR) error {
	proj, err := s.projects.Get(projectID)
	if err != nil || !s.reviewConfig(proj).Block {
		return nil
	}
	latest := s.latestReview(projectID, "", pr.Number)
	switch {
	case latest == nil:
		return apierr.New(apierr.ReviewBlocksMerge, map[string]any{"number": pr.Number, "state": ""},
			"pull request #%d has no review: the project merges only what the reviewer approved", pr.Number)
	case pr.HeadSHA != "" && latest.HeadSHA != pr.HeadSHA:
		return apierr.New(apierr.ReviewBlocksMerge, map[string]any{"number": pr.Number, "state": "stale"},
			"pull request #%d changed since its last review: the project merges only what the reviewer approved", pr.Number)
	case latest.State != protocol.ReviewApproved:
		return apierr.New(apierr.ReviewBlocksMerge, map[string]any{"number": pr.Number, "state": latest.State},
			"the reviewer has not approved pull request #%d (%s): the project merges only what it approved", pr.Number, latest.State)
	}
	return nil
}

// underGit: dir or a folder above it has a .git (a repository, or a
// worktree's link to one). Not git's own answer, which an error (a broken
// config, a timeout) would make a no.
func underGit(dir string) bool {
	for d := filepath.Clean(dir); ; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(d)
		if up == d {
			return false
		}
		d = up
	}
}
