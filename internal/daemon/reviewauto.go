package daemon

import (
	"cmp"
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/session"
	"github.com/elionaz/panal/internal/settings"
	"github.com/elionaz/panal/internal/status"
)

// Automatic reviews (project.Review): every reviewPoll the daemon looks
// at the pull request of each agent session of the projects that ask for
// it. An open one whose head has no review yet gets one (once its session
// is not working: a push may be half done), up to the project's rounds;
// one the reviewer approved at its current head is merged once its checks
// pass, when the project says so (on the host, refused there if the head
// moved since). Nothing here polls while no project has it on.

// reviewPoll is how often; tests shorten it.
var reviewPoll = newDur(time.Minute)

// reviewAutoTO bounds one project's look (host calls included).
const reviewAutoTO = 2 * time.Minute

// reviewAutoState remembers what was already done or said for a pull
// request head, so a tick does not repeat it: "<project>#<number>" →
// "<what>@<sha>".
type reviewAutoState struct {
	mu   sync.Mutex
	done map[string]string
}

// was reports whether what at sha was recorded for pull request key.
func (a *reviewAutoState) was(key, what, sha string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.done[key] == what+"@"+sha
}

// reviewDue: the automatic reviewer will review it of proj at its head
// (as reviewFolder decides): it reviews automatically, the pull request
// is open with a live agent session, has no review at its head, rounds are left
// and no start failed at this head. A running review is the item's own.
func (s *Server) reviewDue(proj project.Project, it protocol.ForgeProjectItem) bool {
	pr := it.PR
	cfg := s.reviewConfig(proj)
	if !cfg.Auto || pr.State != forge.StateOpen || pr.HeadSHA == "" || !s.reviewableOwner(proj.ID, it) {
		return false
	}
	latest := s.latestReview(proj.ID, "", pr.Number)
	if latest != nil && (latest.State == protocol.ReviewRunning || latest.HeadSHA == pr.HeadSHA) {
		return false
	}
	if s.reviewRounds(proj.ID, pr.Number) >= cfg.Rounds {
		return false
	}
	return !s.reviewAuto.was(proj.ID+"#"+strconv.Itoa(pr.Number), "start", pr.HeadSHA)
}

// reviewableOwner: a session reviewProject would review it for runs: an
// agent session (not a shell, not suspended, not a reviewer) that is the
// item's own or works in its worktree. A shell left open there is not
// one (it.SessionLive counts it).
func (s *Server) reviewableOwner(projectID string, it protocol.ForgeProjectItem) bool {
	for _, sess := range s.projectSessions(projectID) {
		if sess.ProfileID == "shell" || sess.Suspended() || !sess.Alive() || s.sessionOrigin(sess.ID) == protocol.OriginReviewer {
			continue
		}
		if sess.ID == it.SessionID {
			return true
		}
		if g := s.sessionGit(sess.ID); it.WorktreeID != "" && g != nil && g.WorktreeID == it.WorktreeID {
			return true
		}
	}
	return false
}

// once reports whether what at sha is new for pull request key (and
// records it).
func (a *reviewAutoState) once(key, what, sha string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.done == nil {
		a.done = map[string]string{}
	}
	v := what + "@" + sha
	if a.done[key] == v {
		return false
	}
	a.done[key] = v
	return true
}

func (s *Server) reviewLoop() {
	for {
		select {
		case <-time.After(reviewPoll.get()):
		case <-s.stop:
			return
		}
		s.reviewTick()
	}
}

// reviewConfig is the reviewer proj gets: its own settings, the general
// ones (settings.yaml review:) for the rest.
func (s *Server) reviewConfig(proj project.Project) settings.Review {
	st, _ := settings.Load(s.cfg.Paths.Settings())
	return proj.Review.Resolve(st.Review)
}

// reviewTick looks at the projects with automatic reviews or merges.
func (s *Server) reviewTick() {
	for _, proj := range s.projects.List() {
		if cfg := s.reviewConfig(proj); !cfg.Auto && !cfg.Merge {
			continue
		}
		ctx, cancel := context.WithTimeout(s.bg, reviewAutoTO)
		s.reviewProject(ctx, proj)
		cancel()
	}
}

// reviewProject handles each folder of proj's agent sessions once.
func (s *Server) reviewProject(ctx context.Context, proj project.Project) {
	seen := map[string]bool{}
	for _, sess := range s.projectSessions(proj.ID) {
		if sess.ProfileID == "shell" || sess.Suspended() || !sess.Alive() || s.sessionOrigin(sess.ID) == protocol.OriginReviewer {
			continue
		}
		g := s.sessionGit(sess.ID)
		if g == nil {
			continue
		}
		key := g.Dir
		if g.WorktreeID != "" {
			key = g.WorktreeID
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		s.reviewFolder(ctx, proj, sess)
		if ctx.Err() != nil {
			return
		}
	}
}

func (s *Server) reviewFolder(ctx context.Context, proj project.Project, sess *session.Session) {
	t, err := s.forgeTarget(ctx, protocol.ForgeRef{SessionID: sess.ID})
	if err != nil {
		return // not a branch with a host (base branch, no remote…)
	}
	f, err := s.forgeFor(t)
	if err != nil {
		return
	}
	pr, err := f.Status(ctx, t.branch)
	if err != nil || pr == nil || pr.State != forge.StateOpen || pr.HeadSHA == "" {
		return // drafts wait until they are ready
	}
	key := proj.ID + "#" + strconv.Itoa(pr.Number)
	cfg := s.reviewConfig(proj)
	latest := s.latestReview(proj.ID, "", pr.Number)
	if latest != nil && latest.State == protocol.ReviewRunning {
		return
	}
	if latest != nil && latest.HeadSHA == pr.HeadSHA {
		if cfg.Merge && latest.State == protocol.ReviewApproved {
			s.reviewMerge(ctx, proj, t, f, pr, key)
		}
		return // reviewed at this commit (approved, changes or failed)
	}
	if !cfg.Auto {
		return
	}
	if sess.State() == status.Running {
		return // maybe pushing more: next time
	}
	if rounds := s.reviewRounds(proj.ID, pr.Number); rounds >= cfg.Rounds {
		if s.reviewAuto.once(key, "limit", pr.HeadSHA) {
			s.log.Info("review: rounds used up", "project", proj.Name, "pr", pr.Number, "rounds", rounds)
			s.reviewNotify(proj, i18n.ReviewNotifyLimit, pr.Number, rounds)
		}
		return
	}
	if !s.reviewAuto.once(key, "start", pr.HeadSHA) {
		return // tried at this commit already (it failed to start)
	}
	if _, err := s.reviewStart(protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{SessionID: sess.ID}, ProfileID: cfg.Agent, Model: cfg.Model}); err != nil {
		s.log.Warn("review: automatic start", "project", proj.Name, "pr", pr.Number, "err", err)
		s.reviewNotify(proj, i18n.ReviewNotifyStartFailed, pr.Number, err.Error())
	}
}

// reviewRounds is how many reviews pull request number of projectID had.
func (s *Server) reviewRounds(projectID string, number int) int {
	s.reviews.mu.Lock()
	defer s.reviews.mu.Unlock()
	n := 0
	for _, r := range s.reviews.list {
		if r.ProjectID == projectID && r.Number == number {
			n++
		}
	}
	return n
}

// reviewMerge merges an approved pull request once its checks pass.
func (s *Server) reviewMerge(ctx context.Context, proj project.Project, t forgeTarget, f forge.Forge, pr *forge.PR, key string) {
	switch {
	case pr.Checks.State == forge.ChecksPending:
		return
	case pr.Checks.State == forge.ChecksFailing:
		if s.reviewAuto.once(key, "failing", pr.HeadSHA) {
			s.reviewNotify(proj, i18n.ReviewNotifyChecks, pr.Number)
		}
		return
	case pr.Conflicts || pr.Blocked:
		if s.reviewAuto.once(key, "blocked", pr.HeadSHA) {
			s.reviewNotify(proj, i18n.ReviewNotifyBlocked, pr.Number)
		}
		return
	}
	if pr.Head != t.branch || !s.reviewAuto.once(key, "merge", pr.HeadSHA) {
		return
	}
	methods, err := f.MergeMethods(ctx)
	if err != nil || len(methods) == 0 {
		s.reviewNotify(proj, i18n.ReviewNotifyMergeFailed, pr.Number, cmp.Or(fmt.Sprint(err), "no merge method allowed"))
		return
	}
	mr, err := f.Merge(ctx, pr.Number, methods[0], t.branch, pr.HeadSHA, true)
	if err != nil {
		s.log.Warn("review: automatic merge", "project", proj.Name, "pr", pr.Number, "err", err)
		s.reviewNotify(proj, i18n.ReviewNotifyMergeFailed, pr.Number, err.Error())
		return
	}
	s.log.Info("review: merged", "project", proj.Name, "pr", pr.Number, "head", pr.HeadSHA, "method", methods[0], "merged", mr.Merged)
	s.forgeChanged(t)
	if mr.Merged {
		s.reviewNotify(proj, i18n.ReviewNotifyMerged, pr.Number)
	} else {
		s.reviewNotify(proj, i18n.ReviewNotifyQueued, pr.Number)
	}
	s.publishReview(proj.ID)
}

// reviewNotify tells the user (the app, or a desktop notification while
// it is closed).
func (s *Server) reviewNotify(proj project.Project, key string, args ...any) {
	st, err := settings.Load(s.cfg.Paths.Settings())
	if err != nil {
		s.log.Warn("settings", "err", err)
	}
	body := i18n.T(st.UI.Lang(), key, args...)
	s.bus.publish(protocol.Event{Type: protocol.EventReview, ProjectID: proj.ID, ProjectName: proj.Name,
		Raised: true, AttentionMessage: body, At: time.Now().UTC()})
	if s.bus.uiCount() > 0 || !st.Notify.ShouldNotify("review") {
		return
	}
	go s.cfg.Notifier(Notification{
		Title:     desktopTitle(proj.Name),
		Body:      body,
		Kind:      "review",
		Osascript: st.Notify.UsesOsascript(),
	})
}

func desktopTitle(projectName string) string {
	return cmp.Or(projectName, "panal")
}
