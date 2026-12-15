package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
)

// forge.project: the pull requests of a project's repository, whoever
// opened them (agents, the user, other people), each with the panal
// session whose branch it is and the reviewer's latest review, plus the
// project's reviewer. What the host says is cached projPRTTL; a loop
// asks again every projPRPoll for projects with live agent sessions, and
// tells the app when the number of open ones changes (the sidebar shows
// it).

const (
	projPRTTL    = time.Minute
	projPROpen   = 50
	projPRRecent = 10
)

var projPRPoll = newDur(2 * time.Minute)

type projPREntry struct {
	at           time.Time
	kind, tool   string
	open, recent []forge.PR
	err          error
}

type projPRCache struct {
	mu     sync.Mutex
	m      map[string]projPREntry // by project id
	counts map[string]int         // open pull requests last told to the app
}

func (s *Server) projectPRForget(projectID string) {
	s.pprs.mu.Lock()
	delete(s.pprs.m, projectID)
	s.pprs.mu.Unlock()
}

// projectRepo is where the project's pull requests live: its folder, the
// remote and the host.
func (s *Server) projectRepo(ctx context.Context, proj project.Project) (forgeTarget, forge.Forge, error) {
	t := forgeTarget{dir: proj.Path, g: sessGit{Mode: protocol.ModeSame, Dir: proj.Path}}
	if !gitx.IsRepo(ctx, t.dir) {
		return t, nil, apierr.New(apierr.NotARepo, map[string]any{"dir": t.dir}, "%s is not a git repository", t.dir)
	}
	branch, _ := gitx.CurrentBranch(ctx, t.dir)
	remote, err := gitx.PushRemote(ctx, t.dir, branch)
	if err != nil {
		return t, nil, err
	}
	t.remote = remote
	if t.remoteURL, err = gitx.RemoteURL(ctx, t.dir, remote); err != nil {
		return t, nil, err
	}
	t.remoteURL = strings.TrimSpace(t.remoteURL)
	f, err := s.forgeFor(t)
	return t, f, err
}

func projectLister(f forge.Forge) (forge.ProjectLister, error) {
	if l, ok := f.(forge.ProjectLister); ok {
		return l, nil
	}
	return nil, apierr.New(apierr.ForgeUnsupported, nil, "%s cannot list the repository's pull requests", f.Kind())
}

// projectPRsFetch asks the host (or the cache, unless refresh).
func (s *Server) projectPRsFetch(proj project.Project, refresh bool) projPREntry {
	s.pprs.mu.Lock()
	e, ok := s.pprs.m[proj.ID]
	s.pprs.mu.Unlock()
	if ok && !refresh && time.Since(e.at) < projPRTTL {
		return e
	}
	ctx, cancel := context.WithTimeout(s.bg, gitPushTO)
	defer cancel()
	e = projPREntry{at: time.Now().UTC()}
	_, f, err := s.projectRepo(ctx, proj)
	var l forge.ProjectLister
	if err == nil {
		e.kind, e.tool = f.Kind(), f.Tool()
		l, err = projectLister(f)
	}
	if err == nil {
		e.open, err = l.ListPRs(ctx, true, projPROpen)
	}
	if err == nil {
		e.recent, err = l.ListPRs(ctx, false, projPRRecent)
	}
	e.err = err
	s.pprs.mu.Lock()
	if s.pprs.m == nil {
		s.pprs.m, s.pprs.counts = map[string]projPREntry{}, map[string]int{}
	}
	s.pprs.m[proj.ID] = e
	n, told := s.pprs.counts[proj.ID]
	changed := err == nil && (!told || n != len(e.open))
	if changed {
		s.pprs.counts[proj.ID] = len(e.open)
	}
	s.pprs.mu.Unlock()
	if changed {
		count := len(e.open)
		s.bus.publish(protocol.Event{Type: protocol.EventForgeProject, ProjectID: proj.ID, PRCount: &count, At: e.at})
	}
	if err != nil {
		s.log.Debug("forge.project", "project", proj.Name, "err", err)
	}
	return e
}

type branchOwner struct{ sessionID, name, worktreeID string }

// branchOwners maps the branches the project's sessions and worktrees
// work on to who works on them (a live session first).
func (s *Server) branchOwners(projectID string) map[string]branchOwner {
	out := map[string]branchOwner{}
	for _, rec := range s.wts.List(projectID) {
		for _, b := range append([]string{rec.Branch}, rec.Branches...) {
			if b != "" {
				out[b] = branchOwner{worktreeID: rec.ID}
			}
		}
	}
	for _, sess := range s.projectSessions(projectID) {
		if sess.ProfileID == "shell" || s.sessionOrigin(sess.ID) == protocol.OriginReviewer {
			continue
		}
		g := s.sessionGit(sess.ID)
		if g == nil || g.Branch == "" {
			continue
		}
		cur, had := out[g.Branch]
		if had && cur.sessionID != "" && !sess.Alive() {
			continue
		}
		out[g.Branch] = branchOwner{sessionID: sess.ID, name: s.displayName(sess), worktreeID: g.WorktreeID}
	}
	return out
}

func (s *Server) forgeProject(p protocol.ForgeProjectParams) (protocol.ForgeProject, error) {
	proj, err := s.projects.Get(p.ProjectID)
	if err != nil {
		return protocol.ForgeProject{}, err
	}
	res := protocol.ForgeProject{ProjectID: proj.ID, Open: []protocol.ForgeProjectItem{}, Recent: []protocol.ForgeProjectItem{},
		Reviewer: s.projectReviewer(proj)}
	e := s.projectPRsFetch(proj, p.Refresh)
	res.Kind, res.Tool, res.At = e.kind, e.tool, e.at
	if e.err != nil {
		if code, data, ok := apierr.Code(e.err); ok && (unavailableCodes[code] || code == apierr.NotARepo) {
			res.Unavailable, res.Message, res.UnavailableData = code, e.err.Error(), data
			return res, nil
		}
		return res, e.err
	}
	owners := s.branchOwners(proj.ID)
	item := func(pr forge.PR) protocol.ForgeProjectItem {
		it := protocol.ForgeProjectItem{PR: pr, Review: s.latestReview(proj.ID, pr.Number)}
		it.Fixing = it.Review != nil && it.Review.Fixer != "" && s.sessionLive(it.Review.Fixer)
		if o, ok := owners[pr.Head]; ok && !pr.Fork {
			it.SessionID, it.SessionName, it.WorktreeID = o.sessionID, o.name, o.worktreeID
			it.SessionLive = o.sessionID != "" && s.sessionLive(o.sessionID)
		}
		return it
	}
	for _, pr := range e.open {
		res.Open = append(res.Open, item(pr))
	}
	for _, pr := range e.recent {
		res.Recent = append(res.Recent, item(pr))
	}
	return res, nil
}

// projectReviewer is proj's reviewer as it applies, and what it does.
func (s *Server) projectReviewer(proj project.Project) protocol.ProjectReviewer {
	cfg := s.reviewConfig(proj)
	r := protocol.ProjectReviewer{Auto: cfg.Auto, Agent: cfg.Agent, Rounds: cfg.Rounds, Merge: cfg.Merge, Learnings: cfg.Learnings, Fix: cfg.Fix, FixAgent: cfg.FixAgent,
		Own: proj.Review != (project.Review{}), Running: []protocol.Review{}}
	s.reviews.mu.Lock()
	for _, rec := range s.reviews.list {
		if rec.ProjectID == proj.ID && rec.State == protocol.ReviewRunning {
			r.Running = append(r.Running, rec.Review)
		}
	}
	s.reviews.mu.Unlock()
	s.learn.mu.Lock()
	for _, l := range s.learn.list {
		if l.ProjectID == proj.ID && l.State == protocol.LearningPending {
			r.PendingLearnings++
		}
	}
	s.learn.mu.Unlock()
	return r
}

// projectPRLoop keeps the open counts of projects with live agent
// sessions current.
func (s *Server) projectPRLoop() {
	for {
		select {
		case <-time.After(projPRPoll.get()):
		case <-s.stop:
			return
		}
		for _, proj := range s.projects.List() {
			if s.projectPRWatched(proj) {
				s.projectPRsFetch(proj, false)
			}
		}
	}
}

func (s *Server) projectPRWatched(proj project.Project) bool {
	if s.reviewConfig(proj).Auto {
		return true
	}
	for _, sess := range s.projectSessions(proj.ID) {
		if sess.ProfileID != "shell" && sess.Alive() {
			return true
		}
	}
	return false
}

// projectPRTarget is pull request number of proj's repository, to review
// it (review.start with ForgeRef.ProjectID): t's branch is the pull
// request's.
func (s *Server) projectPRTarget(ctx context.Context, proj project.Project, number int) (forgeTarget, forge.Forge, *forge.PR, error) {
	t, f, err := s.projectRepo(ctx, proj)
	if err != nil {
		return t, nil, nil, err
	}
	l, err := projectLister(f)
	if err != nil {
		return t, nil, nil, err
	}
	pr, err := l.PR(ctx, number)
	if err != nil {
		return t, nil, nil, err
	}
	if pr == nil {
		return t, nil, nil, fmt.Errorf("no pull request #%d", number)
	}
	if pr.Fork {
		return t, nil, nil, errors.New("this pull request comes from a fork: panal reviews branches of the repository itself")
	}
	t.branch, t.base = pr.Head, pr.Base
	t.baseRef = t.remote + "/" + pr.Base
	return t, f, pr, nil
}
