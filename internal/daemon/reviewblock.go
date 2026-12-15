package daemon

import (
	"context"
	"strings"
	"sync"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
)

// Blocking merges (project.Review.Block): each review sets a commit
// status, panal/review, on the commit it looked at (pending while it
// runs, then success, failure or error), so the host shows it with the
// checks and a branch protection that requires it blocks the merge until
// the reviewer approves the latest commit; and panal itself does not
// merge without that approval unless told to (forge.merge Force).

// sentStatus is the commit status last set for a review; mu keeps a
// review's statuses in order.
type sentStatus struct {
	mu    sync.Mutex
	state string
}

// reviewStatus sets the commit status of review id, as it is now, when
// its project blocks merges. Called after each change of the review (in
// any order, from goroutines): each call sets the current state unless it
// was the last one set, so a quick verdict is never followed by a stale
// "pending". A failure is logged and kept as the review's warning.
func (s *Server) reviewStatus(id string) {
	v, _ := s.reviewSent.LoadOrStore(id, &sentStatus{})
	sent := v.(*sentStatus)
	sent.mu.Lock()
	defer sent.mu.Unlock()
	r, ok := s.reviews.find(func(r reviewRec) bool { return r.ID == id })
	if !ok || r.HeadSHA == "" {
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
	if state == sent.state {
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
	sent.state = state
}

// ownRepo: remoteURL is the project's own repository, the one panal
// reviews (not one in a subfolder, which no review would ever approve).
func (s *Server) ownRepo(ctx context.Context, proj project.Project, remoteURL string) bool {
	own, _, err := s.projectRepo(ctx, proj, "")
	if err != nil {
		return false
	}
	a, okA := gitx.RemoteOf(own.remoteURL)
	b, okB := gitx.RemoteOf(remoteURL)
	return okA && okB && strings.EqualFold(a.Host, b.Host) && strings.EqualFold(a.Path, b.Path)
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
