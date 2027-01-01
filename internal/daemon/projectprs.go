package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/repoconfig"
)

// forge.project: the pull requests of a project's repository, whoever
// opened them (agents, the user, other people), each with the panal
// session whose branch it is and the reviewer's latest review, plus the
// project's reviewer. A project folder that is not a repository itself
// shows those of the repositories in its direct subfolders together, each
// pull request with its subfolder (Repo). What the hosts say is cached
// projPRTTL per project; a loop asks again every projPRPoll for projects
// with live agent sessions, and tells the app when the number of open
// ones changes (the sidebar shows it).

const (
	projPROpen   = 50
	projPRRecent = 10
	// projPRRepos bounds the subfolder repositories looked at.
	projPRRepos = 20
)

var (
	projPRPoll = newDur(2 * time.Minute)
	projPRTTL  = newDur(time.Minute)
)

// projPRRepo is what one repository's host said.
type projPRRepo struct {
	name         string // its subfolder; "" for the project's folder
	dir          string
	kind, tool   string
	open, recent []forge.PR
	err          error
}

type projPREntry struct {
	at time.Time
	// repos: the project's folder alone, or (sub) the repositories in its
	// subfolders.
	repos []projPRRepo
	sub   bool
}

// openCount is how many pull requests are open in the repositories that
// answered; ok: some did.
func (e projPREntry) openCount() (n int, ok bool) {
	for _, r := range e.repos {
		if r.err == nil {
			n, ok = n+len(r.open), true
		}
	}
	return n, ok
}

type projPRCache struct {
	mu     sync.Mutex
	m      map[string]projPREntry // by project id
	counts map[string]int         // open pull requests last told to the app
	sigs   map[string]string      // what they showed then (openSig)
	// panal: the project had an open pull request of panal's (a session's
	// or worktree's branch, or reviewed) when last listed: the loop keeps
	// watching it with no live session (the "Needs me" view).
	panal map[string]bool
}

// openSig is what the app shows of the open pull requests that answered:
// a change (a new commit, checks, conflicts, the host's review) is told.
func (e projPREntry) openSig() string {
	var b strings.Builder
	for _, r := range e.repos {
		if r.err != nil {
			continue
		}
		for _, pr := range r.open {
			fmt.Fprintf(&b, "%s#%d %s %s %s %d/%d/%d %t %t %s|", r.name, pr.Number, pr.State, pr.HeadSHA, pr.Checks.State,
				pr.Checks.Passed, pr.Checks.Failed, pr.Checks.Pending, pr.Conflicts, pr.Blocked, pr.Review)
		}
	}
	return b.String()
}

func (s *Server) projectPRForget(projectID string) {
	s.pprs.mu.Lock()
	delete(s.pprs.m, projectID)
	s.pprs.mu.Unlock()
}

// subRepos are the repositories in dir's direct subfolders (hidden ones
// and node_modules aside), by name, for a project folder that is not one.
func subRepos(ctx context.Context, dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		n := e.Name()
		if !e.IsDir() || strings.HasPrefix(n, ".") || n == "node_modules" {
			continue
		}
		sub := filepath.Join(dir, n)
		if _, err := os.Stat(filepath.Join(sub, ".git")); err != nil || !gitx.IsRepo(ctx, sub) {
			continue
		}
		if out = append(out, n); len(out) == projPRRepos {
			break
		}
	}
	return out
}

// projectRepo is where pull requests of the project live: its folder (repo
// "") or the repository in its subfolder repo, the remote and the host.
func (s *Server) projectRepo(ctx context.Context, proj project.Project, repo string) (forgeTarget, forge.Forge, error) {
	dir := proj.Path
	if repo != "" {
		if repo != filepath.Base(repo) || strings.HasPrefix(repo, ".") {
			return forgeTarget{}, nil, fmt.Errorf("%q is not a subfolder of the project", repo)
		}
		dir = filepath.Join(proj.Path, repo)
	}
	t := forgeTarget{dir: dir, g: sessGit{Mode: protocol.ModeSame, Dir: dir}}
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

// repoLister finds the host of a repository and what lists its pull
// requests (tests give a fake one).
type repoLister func(ctx context.Context, repo string) (kind, tool string, l forge.ProjectLister, err error)

// listRepos asks each repository's host (all at once) for its pull
// requests; one failing leaves the others be.
func listRepos(ctx context.Context, repos []projPRRepo, lister repoLister) {
	var wg sync.WaitGroup
	for i := range repos {
		wg.Add(1)
		go func(r *projPRRepo) {
			defer wg.Done()
			var l forge.ProjectLister
			r.kind, r.tool, l, r.err = lister(ctx, r.name)
			if r.err == nil {
				r.open, r.err = l.ListPRs(ctx, true, projPROpen)
			}
			if r.err == nil {
				r.recent, r.err = l.ListPRs(ctx, false, projPRRecent)
			}
		}(&repos[i])
	}
	wg.Wait()
}

// projectPRsFetch asks the hosts (or the cache, unless refresh).
func (s *Server) projectPRsFetch(proj project.Project, refresh bool) projPREntry {
	s.pprs.mu.Lock()
	e, ok := s.pprs.m[proj.ID]
	s.pprs.mu.Unlock()
	if ok && !refresh && time.Since(e.at) < projPRTTL.get() {
		return e
	}
	ctx, cancel := context.WithTimeout(s.bg, gitPushTO)
	defer cancel()
	e = projPREntry{at: time.Now().UTC(), repos: []projPRRepo{{dir: proj.Path}}}
	if !gitx.IsRepo(ctx, proj.Path) {
		if names := subRepos(ctx, proj.Path); len(names) > 0 {
			e.repos, e.sub = nil, true
			for _, n := range names {
				e.repos = append(e.repos, projPRRepo{name: n, dir: filepath.Join(proj.Path, n)})
			}
		}
	}
	listRepos(ctx, e.repos, func(ctx context.Context, repo string) (string, string, forge.ProjectLister, error) {
		_, f, err := s.projectRepo(ctx, proj, repo)
		if err != nil {
			return "", "", nil, err
		}
		l, err := projectLister(f)
		return f.Kind(), f.Tool(), l, err
	})
	count, counted := e.openCount()
	sig := e.openSig()
	s.pprs.mu.Lock()
	if s.pprs.m == nil {
		s.pprs.m, s.pprs.counts, s.pprs.sigs = map[string]projPREntry{}, map[string]int{}, map[string]string{}
	}
	s.pprs.m[proj.ID] = e
	n, told := s.pprs.counts[proj.ID]
	changed := counted && (!told || n != count || s.pprs.sigs[proj.ID] != sig)
	if changed {
		s.pprs.counts[proj.ID], s.pprs.sigs[proj.ID] = count, sig
	}
	s.pprs.mu.Unlock()
	if changed {
		s.bus.publish(protocol.Event{Type: protocol.EventForgeProject, ProjectID: proj.ID, PRCount: &count, At: e.at})
	}
	for _, r := range e.repos {
		if r.err != nil {
			s.log.Debug("forge.project", "project", proj.Name, "repo", r.name, "err", r.err)
		}
	}
	return e
}

type branchOwner struct{ sessionID, name, worktreeID string }

// within reports whether path is dir or inside it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// branchOwners maps the branches the project's sessions and worktrees
// work on to who works on them (a live session first). A repo dir (a
// subfolder's repository) keeps only those working in it.
func (s *Server) branchOwners(projectID, repo string) map[string]branchOwner {
	out := map[string]branchOwner{}
	for _, rec := range s.wts.List(projectID) {
		if repo != "" && !within(repo, rec.Repo) {
			continue
		}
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
		if repo != "" {
			dir := g.Dir
			if g.WorktreeID != "" {
				if rec, err := s.wts.Get(g.WorktreeID); err == nil {
					dir = rec.Repo
				}
			}
			if !within(repo, dir) {
				continue
			}
		}
		cur, had := out[g.Branch]
		if had && cur.sessionID != "" && !sess.Alive() {
			continue
		}
		out[g.Branch] = branchOwner{sessionID: sess.ID, name: s.displayName(sess), worktreeID: g.WorktreeID}
	}
	return out
}

// repoPR is a pull request and the subfolder of its repository.
type repoPR struct {
	repo string
	pr   forge.PR
}

// mergeRepoPRs is the open and the latest merged or closed pull requests
// of repos: the host's order for a single one; for several, newest first
// (the merged or closed bounded to projPRRecent).
func mergeRepoPRs(repos []projPRRepo) (open, recent []repoPR) {
	for _, r := range repos {
		for _, pr := range r.open {
			open = append(open, repoPR{r.name, pr})
		}
		for _, pr := range r.recent {
			recent = append(recent, repoPR{r.name, pr})
		}
	}
	if len(repos) > 1 {
		newest := func(a, b repoPR) int { return b.pr.UpdatedAt.Compare(a.pr.UpdatedAt) }
		slices.SortStableFunc(open, newest)
		slices.SortStableFunc(recent, newest)
		if len(recent) > projPRRecent {
			recent = recent[:projPRRecent]
		}
	}
	return open, recent
}

func (s *Server) forgeProject(p protocol.ForgeProjectParams) (protocol.ForgeProject, error) {
	proj, err := s.projects.Get(p.ProjectID)
	if err != nil {
		return protocol.ForgeProject{}, err
	}
	res := protocol.ForgeProject{ProjectID: proj.ID, Open: []protocol.ForgeProjectItem{}, Recent: []protocol.ForgeProjectItem{},
		Reviewer: s.projectReviewer(proj)}
	e := s.projectPRsFetch(proj, p.Refresh)
	res.At = e.at
	owners := map[string]map[string]branchOwner{}
	for _, r := range e.repos {
		res.Kind, res.Tool = cmpOr(res.Kind, r.kind), cmpOr(res.Tool, r.tool)
		if !e.sub {
			if r.err != nil {
				if code, data, ok := apierr.Code(r.err); ok && (unavailableCodes[code] || code == apierr.NotARepo) {
					res.Unavailable, res.Message, res.UnavailableData = code, r.err.Error(), data
					return res, nil
				}
				return res, r.err
			}
			owners[""] = s.branchOwners(proj.ID, "")
			continue
		}
		pr := protocol.ForgeProjectRepo{Name: r.name, Kind: r.kind, Tool: r.tool}
		if r.err != nil {
			code, _, _ := apierr.Code(r.err)
			pr.Unavailable, pr.Message = code, r.err.Error()
		} else {
			owners[r.name] = s.branchOwners(proj.ID, r.dir)
		}
		res.Repos = append(res.Repos, pr)
	}
	var roles []repoconfig.Role
	if cfg, trusted, err := s.projectRoles(proj); err == nil && trusted {
		roles = cfg.Roles
	}
	item := func(rp repoPR, merged bool) protocol.ForgeProjectItem {
		it := protocol.ForgeProjectItem{PR: rp.pr, Repo: rp.repo, Review: s.latestReview(proj.ID, rp.repo, rp.pr.Number)}
		it.Fixing = it.Review != nil && it.Review.Fixer != "" && s.sessionLive(it.Review.Fixer)
		if o, ok := owners[rp.repo][rp.pr.Head]; ok && !rp.pr.Fork {
			it.SessionID, it.SessionName, it.WorktreeID = o.sessionID, o.name, o.worktreeID
			it.SessionLive = s.ownerLive(o)
		}
		if rp.repo == "" {
			it.Roles = s.itemRoles(proj.ID, roles, it, merged)
		}
		return it
	}
	open, recent := mergeRepoPRs(e.repos)
	panal := false
	for _, rp := range open {
		it := item(rp, false)
		panal = panal || panalPR(it)
		res.Open = append(res.Open, it)
	}
	for _, rp := range recent {
		res.Recent = append(res.Recent, item(rp, true))
	}
	s.pprs.mu.Lock()
	if s.pprs.panal == nil {
		s.pprs.panal = map[string]bool{}
	}
	s.pprs.panal[proj.ID] = panal
	s.pprs.mu.Unlock()
	return res, nil
}

// panalPR reports whether it is panal's: a session's or worktree's branch,
// or a pull request panal reviewed.
func panalPR(it protocol.ForgeProjectItem) bool {
	return it.SessionID != "" || it.WorktreeID != "" || it.Review != nil
}

// forgeNeeds is forge.needs: every project's pull requests of panal's (all
// projects asked at once; one that fails or has no code host is left out).
func (s *Server) forgeNeeds(p protocol.ForgeNeedsParams) protocol.ForgeNeeds {
	projs := s.projects.List()
	results := make([]protocol.ForgeProject, len(projs))
	oks := make([]bool, len(projs))
	var wg sync.WaitGroup
	for i, proj := range projs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := s.forgeProject(protocol.ForgeProjectParams{ProjectID: proj.ID, Refresh: p.Refresh})
			oks[i] = err == nil && res.Unavailable == ""
			results[i] = res
		}()
	}
	wg.Wait()
	out := protocol.ForgeNeeds{Open: []protocol.ForgeProjectItem{}, Merged: []protocol.ForgeProjectItem{}, Counts: map[string]int{}, Fixes: map[string]string{}}
	for i, res := range results {
		if !oks[i] {
			continue
		}
		out.Counts[projs[i].ID] = len(res.Open)
		out.Fixes[projs[i].ID] = res.Reviewer.Fix
		for _, it := range res.Open {
			if panalPR(it) {
				it.ProjectID = projs[i].ID
				it.ReviewDue = s.reviewDue(projs[i], it)
				out.Open = append(out.Open, it)
			}
		}
		for _, it := range res.Recent {
			if it.PR.State == forge.StateMerged && (it.SessionID != "" || it.WorktreeID != "") {
				it.ProjectID = projs[i].ID
				out.Merged = append(out.Merged, it)
			}
		}
	}
	return out
}

// projectReviewer is proj's reviewer as it applies, and what it does.
func (s *Server) projectReviewer(proj project.Project) protocol.ProjectReviewer {
	cfg := s.reviewConfig(proj)
	r := protocol.ProjectReviewer{Auto: cfg.Auto, Agent: cfg.Agent, Model: cfg.Model, Rounds: cfg.Rounds, Merge: cfg.Merge, Learnings: cfg.Learnings, Fix: cfg.Fix, FixAgent: cfg.FixAgent, Block: cfg.Block,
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

// projectPRLoop keeps what the app shows of the open pull requests of
// projects with live agent sessions, an automatic reviewer or an open
// pull request of panal's current.
func (s *Server) projectPRLoop() {
	for {
		select {
		case <-time.After(projPRPoll.get()):
		case <-s.stop:
			return
		}
		for _, proj := range s.projects.List() {
			if s.projectPRWatched(proj) {
				// forge.project, not only the fetch: it also tells whether
				// an open pull request of panal's is left (a merged one
				// stops the watch with no app connected).
				_, _ = s.forgeProject(protocol.ForgeProjectParams{ProjectID: proj.ID})
			}
		}
	}
}

func (s *Server) projectPRWatched(proj project.Project) bool {
	if s.reviewConfig(proj).Auto {
		return true
	}
	s.pprs.mu.Lock()
	panal := s.pprs.panal[proj.ID]
	s.pprs.mu.Unlock()
	if panal {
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
// request's. Not for its subfolders' repositories (review.start refuses
// them).
func (s *Server) projectPRTarget(ctx context.Context, proj project.Project, number int) (forgeTarget, forge.Forge, *forge.PR, error) {
	t, f, err := s.projectRepo(ctx, proj, "")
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
