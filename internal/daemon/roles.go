package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/atomicfile"
	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/mailbox"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/repoconfig"
	"github.com/elionaz/panal/internal/session"
)

// Roles (docs/roles.md): agents with a fixed task, from the repository's
// .panal.yaml, that panal sets to work by itself at a moment of one of
// its pull requests (the CI failed, it was opened, the reviewer approved
// it, it was merged). Every rolePoll the daemon looks at the pull
// requests of each project whose roles the user trusted; a role's moment
// counts once per key (the head commit, or "open" / "merged"), up to its
// attempts per pull request. The task goes to the pull request's live
// session as a message, or to a session panal starts for the role.
// Only panal's own pull requests (a session's or worktree's branch, or
// one panal reviewed), never a fork's.

// rolePoll is how often; tests shorten it.
var rolePoll = newDur(time.Minute)

// roleTO bounds one project's look (host calls included).
const roleTO = 2 * time.Minute

// roleSpawnGrace: how long a run may wait for its session to be known.
const roleSpawnGrace = 2 * time.Minute

// roleMessageMax: how long a task sent as a message may go unreported.
const roleMessageMax = 6 * time.Hour

// sessState is what roleRunStale knows of a run's session.
type sessState int

const (
	sessUnknown sessState = iota // not found (not started yet, or removed)
	sessLive
	sessEnded // exited or suspended
)

func (s *Server) sessStateOf(id string) sessState {
	sess, err := s.lookup(id)
	switch {
	case err != nil:
		return sessUnknown
	case sess.Alive() && !sess.Suspended():
		return sessLive
	}
	return sessEnded
}

const (
	roleKeep       = 500  // runs kept (all projects)
	roleSummaryMax = 2000 // a run's summary
)

type roleBook struct {
	mu   sync.Mutex // a leaf lock
	path string
	Runs []protocol.RoleRun `json:"runs"` // newest first
	// Primed: each project's roles digest whose first look is done (what
	// was there then for pr-opened and pr-merged is not run).
	Primed map[string]string `json:"primed,omitempty"`
	told   map[string]bool   // gave-up notices sent, "<project>#<n> <role>"
}

func loadRoles(path string) *roleBook {
	b := &roleBook{path: path}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, b)
	}
	if b.Primed == nil {
		b.Primed = map[string]string{}
	}
	b.told = map[string]bool{}
	return b
}

func (b *roleBook) saveLocked() error {
	if len(b.Runs) > roleKeep {
		b.Runs = b.Runs[:roleKeep]
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Replace(b.path, data, 0o600)
}

// add records run (newest first).
func (b *roleBook) add(run protocol.RoleRun) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Runs = slices.Insert(b.Runs, 0, run)
	return b.saveLocked()
}

// update changes the run with id; false when there is none.
func (b *roleBook) update(id string, change func(*protocol.RoleRun)) (protocol.RoleRun, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.Runs {
		if b.Runs[i].ID == id {
			change(&b.Runs[i])
			return b.Runs[i], true, b.saveLocked()
		}
	}
	return protocol.RoleRun{}, false, nil
}

// of is projectID's runs of role on pull request number still counted
// (not cleared), newest first.
func (b *roleBook) of(projectID, role string, number int) []protocol.RoleRun {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []protocol.RoleRun
	for _, r := range b.Runs {
		if r.ProjectID == projectID && r.Role == role && r.Number == number && !r.Cleared {
			out = append(out, r)
		}
	}
	return out
}

// used counts the attempts among runs (skipped ones are not).
func used(runs []protocol.RoleRun) int {
	n := 0
	for _, r := range runs {
		if r.State != protocol.RoleRunSkipped {
			n++
		}
	}
	return n
}

func running(r protocol.RoleRun) bool { return r.State == protocol.RoleRunRunning }

// gaveUpOn: r's attempts on a pull request (runs, newest first) are used
// while its moment key is still there and not handled: no run for it, or
// the last one for it failed. A role that did its task is not giving up
// because its moment stays (a pr-opened pull request is still open).
func gaveUpOn(r repoconfig.Role, runs []protocol.RoleRun, key string) bool {
	if key == "" || used(runs) < r.Attempts || slices.ContainsFunc(runs, running) {
		return false
	}
	for _, x := range runs {
		if x.Key == key && x.State != protocol.RoleRunSkipped {
			return x.State == protocol.RoleRunFailed
		}
	}
	return true
}

// roleRunStale: why a running run is over though it never reported ("":
// it is not). sess: its session's state (sessLive, sessEnded, or
// sessUnknown: not found, as in the moment between its id being given and
// the session starting, or once it was removed); open: its pull request
// is still listed open. A run whose session is gone ended without reporting
// (a role's own session exited, was closed, or died with the daemon; the
// session a message went to is gone). One sent as a message also ends when
// its pull request is no longer open, or after roleMessageMax: that
// session is the user's and may never get to it. A new head does not end
// it: the task says to push before reporting, so the session's own push
// moves the head (and the checks) first.
// Before its session is known (spawning), a run is left alone for
// roleSpawnGrace.
func roleRunStale(run protocol.RoleRun, sess sessState, open bool, now time.Time) string {
	if run.State != protocol.RoleRunRunning {
		return ""
	}
	if run.SessionID == "" || sess == sessUnknown {
		if now.Sub(run.At) > roleSpawnGrace {
			if run.SessionID == "" {
				return "its session never started"
			}
			return "it ended without reporting (panal role done)"
		}
		return ""
	}
	if sess == sessEnded {
		return "it ended without reporting (panal role done)"
	}
	if !run.Own && !open && run.On != repoconfig.OnPRMerged {
		return "the pull request closed before a report"
	}
	if !run.Own && now.Sub(run.At) > roleMessageMax {
		return "no report in time"
	}
	return ""
}

// handled: a run took key (working on it, done, or skipped); a failed one
// leaves it for another attempt.
func handled(runs []protocol.RoleRun, key string) bool {
	return slices.ContainsFunc(runs, func(r protocol.RoleRun) bool { return r.Key == key && r.State != protocol.RoleRunFailed })
}

func hasKey(runs []protocol.RoleRun, key string) bool {
	return slices.ContainsFunc(runs, func(r protocol.RoleRun) bool { return r.Key == key })
}

// projectRoles reads proj's roles and whether the user trusted them.
func (s *Server) projectRoles(proj project.Project) (repoconfig.Config, bool, error) {
	if !gitx.IsRepo(context.Background(), proj.Path) {
		return repoconfig.Config{}, false, nil // roles live in a repository's .panal.yaml
	}
	cfg, err := repoconfig.Load(proj.Path)
	if err != nil {
		return cfg, false, err
	}
	return cfg, s.trust.AllowedRoles(proj.Path, repoconfig.RolesDigest(cfg.Roles)), nil
}

func (s *Server) roleLoop() {
	for {
		select {
		case <-time.After(rolePoll.get()):
		case <-s.stop:
			return
		}
		s.roleTick()
	}
}

// roleTick looks at the projects with trusted roles.
func (s *Server) roleTick() {
	for _, proj := range s.projects.List() {
		cfg, trusted, err := s.projectRoles(proj)
		if err != nil || !trusted || len(cfg.Roles) == 0 {
			continue
		}
		res, err := s.forgeProject(protocol.ForgeProjectParams{ProjectID: proj.ID})
		if err != nil || res.Unavailable != "" {
			continue
		}
		ctx, cancel := context.WithTimeout(s.bg, roleTO)
		s.roleProject(ctx, proj, cfg.Roles, res)
		cancel()
	}
}

// roleMoment: the key of role's moment on it now ("" when it is not
// its moment). merged: it is one of the recent (closed) ones.
func roleMoment(r repoconfig.Role, it protocol.ForgeProjectItem, merged bool) string {
	pr := it.PR
	open := !merged && (pr.State == forge.StateOpen || pr.State == forge.StateDraft)
	switch r.On {
	case repoconfig.OnCIFailed:
		if open && pr.HeadSHA != "" && len(ciFailing(pr.Checks)) > 0 {
			return pr.HeadSHA
		}
	case repoconfig.OnPROpened:
		if open {
			return "open"
		}
	case repoconfig.OnReviewApproved:
		if open && pr.HeadSHA != "" && it.Review != nil && it.Review.State == protocol.ReviewApproved && it.Review.HeadSHA == pr.HeadSHA {
			return pr.HeadSHA
		}
	case repoconfig.OnPRMerged:
		if merged && pr.State == forge.StateMerged {
			return "merged"
		}
	}
	return ""
}

// ciFailing: the failed checks, panal's own review left out (a review
// asking for changes goes to the session or the fixer).
func ciFailing(c forge.Checks) []string {
	var out []string
	for _, n := range c.Failing {
		if n != forge.StatusContext {
			out = append(out, n)
		}
	}
	if len(out) == 0 && c.Failed > len(c.Failing) {
		out = append(out, "?") // failed ones the host did not name
	}
	return out
}

// roleProject gives each role its task where its moment came.
func (s *Server) roleProject(ctx context.Context, proj project.Project, roles []repoconfig.Role, res protocol.ForgeProject) {
	digest := repoconfig.RolesDigest(roles)
	s.roles.mu.Lock()
	primed := s.roles.Primed[proj.ID] == digest
	s.roles.mu.Unlock()
	type cand struct {
		it     protocol.ForgeProjectItem
		merged bool
	}
	var items []cand
	for _, it := range res.Open {
		items = append(items, cand{it, false})
	}
	for _, it := range res.Recent {
		items = append(items, cand{it, true})
	}
	s.roleReap(proj, func(number int) bool {
		for _, c := range items {
			st := c.it.PR.State
			if c.it.PR.Number == number && c.it.Repo == "" && !c.merged && (st == forge.StateOpen || st == forge.StateDraft) {
				return true
			}
		}
		return false
	})
	for _, r := range roles {
		for _, c := range items {
			it := c.it
			if it.Repo != "" || it.PR.Fork || !panalPR(it) {
				continue
			}
			key := roleMoment(r, it, c.merged)
			if key == "" {
				continue
			}
			runs := s.roles.of(proj.ID, r.Name, it.PR.Number)
			if !hasKey(runs, key) && !primed && (r.On == repoconfig.OnPROpened || r.On == repoconfig.OnPRMerged) {
				// There before the roles were trusted: not theirs.
				_ = s.roles.add(protocol.RoleRun{ID: newID(), ProjectID: proj.ID, Role: r.Name, On: r.On, Number: it.PR.Number,
					Title: it.PR.Title, URL: it.PR.URL, Key: key, State: protocol.RoleRunSkipped, At: time.Now().UTC()})
				continue
			}
			if n := used(runs); gaveUpOn(r, runs, key) {
				told := fmt.Sprintf("%s#%d %s", proj.ID, it.PR.Number, r.Name)
				s.roles.mu.Lock()
				first := !s.roles.told[told]
				s.roles.told[told] = true
				s.roles.mu.Unlock()
				if first {
					s.log.Info("role: gave up", "project", proj.Name, "role", r.Name, "pr", it.PR.Number, "attempts", n)
					s.reviewNotify(proj, i18n.RoleNotifyGaveUp, r.Name, it.PR.Number, n)
					s.publishReview(proj.ID)
				}
				continue
			}
			if handled(runs, key) || used(runs) >= r.Attempts {
				continue
			}
			if s.roleBusy(proj.ID, it.PR.Number) {
				continue // one role at a time on a pull request: next time
			}
			s.roleStart(ctx, proj, r, it, key)
			if ctx.Err() != nil {
				return
			}
		}
	}
	if !primed {
		s.roles.mu.Lock()
		s.roles.Primed[proj.ID] = digest
		_ = s.roles.saveLocked()
		s.roles.mu.Unlock()
	}
}

// roleBusy: a role still works on pull request number, in a session of
// its own or as a message to the pull request's session (one role at a
// time: a second agent would push over it, and the session could not
// tell two tasks apart).
func (s *Server) roleBusy(projectID string, number int) bool {
	s.roles.mu.Lock()
	defer s.roles.mu.Unlock()
	for _, r := range s.roles.Runs {
		if r.ProjectID == projectID && r.Number == number && r.State == protocol.RoleRunRunning {
			return true
		}
	}
	return false
}

// roleReap ends proj's running runs that are over without a report
// (roleRunStale), so they count as a failed attempt and do not block the
// role. open: a pull request is listed open.
func (s *Server) roleReap(proj project.Project, open func(int) bool) {
	s.roles.mu.Lock()
	var check []protocol.RoleRun
	for _, r := range s.roles.Runs {
		if r.ProjectID == proj.ID && r.State == protocol.RoleRunRunning {
			check = append(check, r)
		}
	}
	s.roles.mu.Unlock()
	now := time.Now().UTC()
	for _, run := range check {
		st := sessUnknown
		if run.SessionID != "" {
			st = s.sessStateOf(run.SessionID)
		}
		why := roleRunStale(run, st, open(run.Number), now)
		if why == "" {
			continue
		}
		_, _, _ = s.roles.update(run.ID, func(x *protocol.RoleRun) {
			if x.State == protocol.RoleRunRunning {
				x.State, x.Error, x.DoneAt = protocol.RoleRunFailed, why, now
			}
		})
		s.log.Info("role: run ended", "project", proj.Name, "role", run.Role, "pr", run.Number, "why", why)
		s.publishReview(proj.ID)
	}
}

// roleOwner is the live agent session working on it (the item's own or
// one in its worktree), nil for none; reviewers are not.
func (s *Server) roleOwner(projectID string, it protocol.ForgeProjectItem) *session.Session {
	for _, sess := range s.projectSessions(projectID) {
		if sess.ProfileID == "shell" || sess.Suspended() || !sess.Alive() || s.sessionOrigin(sess.ID) == protocol.OriginReviewer {
			continue
		}
		if sess.ID == it.SessionID {
			return sess
		}
		if g := s.sessionGit(sess.ID); it.WorktreeID != "" && g != nil && g.WorktreeID == it.WorktreeID {
			return sess
		}
	}
	return nil
}

// roleStart gives r its task on it: to the pull request's live session,
// or to a session of its own.
func (s *Server) roleStart(ctx context.Context, proj project.Project, r repoconfig.Role, it protocol.ForgeProjectItem, key string) {
	pr := it.PR
	run := protocol.RoleRun{ID: newID(), ProjectID: proj.ID, Role: r.Name, On: r.On, Number: pr.Number, Title: pr.Title,
		URL: pr.URL, Key: key, HeadSHA: pr.HeadSHA, State: protocol.RoleRunRunning, At: time.Now().UTC()}
	to := s.roleOwner(proj.ID, it)
	if to != nil && r.On != repoconfig.OnPRMerged {
		run.SessionID = to.ID
	} else {
		to = nil
		run.Own, run.Serves = true, roleServes(it)
	}
	// Recorded before its task is given: the agent may report at once.
	if err := s.roles.add(run); err != nil {
		s.log.Warn("roles.json", "err", err)
	}
	var err error
	if to != nil {
		err = s.roleTell(to, r, it)
	} else {
		var id, prof string
		id, prof, err = s.roleSpawn(ctx, proj, r, it, run.ID)
		run, _, _ = s.roles.update(run.ID, func(x *protocol.RoleRun) { x.SessionID, x.ProfileID = cmpOr(x.SessionID, id), prof })
	}
	if err != nil {
		_, _, _ = s.roles.update(run.ID, func(x *protocol.RoleRun) {
			x.State, x.Error, x.DoneAt = protocol.RoleRunFailed, err.Error(), time.Now().UTC()
		})
		s.log.Warn("role: start", "project", proj.Name, "role", r.Name, "pr", pr.Number, "err", err)
		s.reviewNotify(proj, i18n.RoleNotifyStartFailed, r.Name, pr.Number, err.Error())
	} else {
		s.log.Info("role started", "project", proj.Name, "role", r.Name, "pr", pr.Number, "session", run.SessionID, "own", run.Own)
	}
	s.publishReview(proj.ID)
}

// roleServes: the session whose pull request it is (a role session hangs
// under it): the item's owner, else the session its review served.
func roleServes(it protocol.ForgeProjectItem) string {
	if it.Review != nil {
		return cmpOr(cmpOr(it.Review.Serves, it.Review.Author), it.SessionID)
	}
	return it.SessionID
}

// roleTell sends r's task to the pull request's live session.
func (s *Server) roleTell(to *session.Session, r repoconfig.Role, it protocol.ForgeProjectItem) error {
	if !s.messagesEnabled() {
		return errors.New("messages between sessions are off (Settings › Messages)")
	}
	body := roleTask(r, it, false)
	m, err := s.mail.Add(mailbox.Message{ProjectID: to.ProjectID, From: mailbox.Panal, FromName: "role " + r.Name,
		To: to.ID, ToName: s.displayName(to), Body: body, Held: !s.messagesAuto(to.ProjectID)})
	if err != nil {
		return err
	}
	s.publishMessages(to.ProjectID, to.ID)
	s.bus.publish(protocol.Event{Type: protocol.EventMessageSent, ProjectID: to.ProjectID, SessionID: to.ID,
		MsgID: m.ID, MsgFrom: m.From, MsgFromName: m.FromName, MsgTo: m.To, MsgToName: m.ToName,
		MsgExcerpt: excerpt(m.Body), MsgHeld: m.Held, At: m.At})
	return nil
}

// roleProfile: the role's agent, else the pull request's session's, else
// the reviewer's.
func (s *Server) roleProfile(proj project.Project, r repoconfig.Role, it protocol.ForgeProjectItem) string {
	if r.Agent != "" {
		return r.Agent
	}
	for _, id := range []string{it.SessionID, roleServes(it)} {
		if sess, err := s.lookup(id); id != "" && err == nil && sess.ProfileID != "shell" {
			return sess.ProfileID
		}
	}
	return s.reviewConfig(proj).Agent
}

// roleSpawn starts a session of panal's for r: in the pull request's
// worktree (or a new one on its branch); for pr-merged, a new worktree on
// a new branch from the base.
func (s *Server) roleSpawn(ctx context.Context, proj project.Project, r repoconfig.Role, it protocol.ForgeProjectItem, runID string) (string, string, error) {
	prof := s.roleProfile(proj, r, it)
	if prof == "" {
		return "", "", errors.New("no agent to run it: set the role's agent in .panal.yaml")
	}
	sctx, cancel := context.WithTimeout(ctx, gitPushTO)
	defer cancel()
	t, _, pr, err := s.projectPRTarget(sctx, proj, it.PR.Number)
	if err != nil {
		return "", "", err
	}
	sp := protocol.SpawnParams{ProjectID: proj.ID, ProfileID: prof, Prompt: roleTask(r, protocol.ForgeProjectItem{PR: *pr, Review: it.Review}, true)}
	extra := spawnExtra{origin: protocol.OriginRole, started: func(id string) {
		// Before its process starts: it may report at once.
		_, _, _ = s.roles.update(runID, func(x *protocol.RoleRun) { x.SessionID = id })
	}}
	if r.On == repoconfig.OnPRMerged {
		sp.Mode, sp.Base = protocol.ModeWorktree, t.baseRef
		sp.Branch = fmt.Sprintf("role/%s-%d", r.Name, pr.Number)
	} else {
		o := s.branchOwners(proj.ID, "")[pr.Head]
		if rec, err := s.wts.Get(o.worktreeID); o.worktreeID != "" && err == nil && dirExists(rec.Path) {
			sp.WorktreeID = rec.ID
		} else {
			head, err := s.reviewHead(sctx, t, pr)
			if err != nil {
				return "", "", err
			}
			sp.Mode, sp.Base = protocol.ModeWorktree, t.baseRef
			extra.on = &hostBranch{branch: pr.Head, commit: head, remote: t.remote}
		}
	}
	info, err := s.spawnWith(sp, extra)
	if code, _, ok := apierr.Code(err); ok && code == apierr.SetupUntrusted {
		sp.SkipSetup = true // the agent can run what it needs itself
		info, err = s.spawnWith(sp, extra)
	}
	if err != nil {
		return "", prof, err
	}
	_, _ = s.rename(protocol.RenameParams{SessionID: info.ID, Name: fmt.Sprintf("%s #%d", r.Name, pr.Number)})
	return info.ID, prof, nil
}

// roleTask is what the role's agent is told. own: it runs in a session of
// its own (else the pull request's session gets it as a message).
func roleTask(r repoconfig.Role, it protocol.ForgeProjectItem, own bool) string {
	pr := it.PR
	var b strings.Builder
	fmt.Fprintf(&b, "You are the project's %q role (from its .panal.yaml). Its moment came on pull request #%d %q (%s), branch %s into %s",
		r.Name, pr.Number, pr.Title, pr.URL, pr.Head, pr.Base)
	switch r.On {
	case repoconfig.OnCIFailed:
		fmt.Fprintf(&b, ": its checks failed at commit %s (%s).", short(pr.HeadSHA), strings.Join(ciFailing(pr.Checks), ", "))
	case repoconfig.OnPROpened:
		b.WriteString(": it was opened.")
	case repoconfig.OnReviewApproved:
		fmt.Fprintf(&b, ": panal's reviewer approved commit %s.", short(pr.HeadSHA))
	case repoconfig.OnPRMerged:
		b.WriteString(": it was merged.")
	}
	b.WriteString("\n\nYour task:\n")
	b.WriteString(r.Task)
	b.WriteString("\n\n")
	switch {
	case r.On == repoconfig.OnPRMerged:
		fmt.Fprintf(&b, "You are in a new worktree on a new branch from %s. If you change anything, commit, push the branch and open a pull request for it. ", pr.Base)
	case own:
		fmt.Fprintf(&b, "No session works on the pull request now: work here, on branch %s (if it is not checked out, `git switch %s`; then `git pull --ff-only`). ", pr.Head, pr.Head)
		b.WriteString("Commit and push with `git push` to the pull request's branch (never force). ")
	default:
		b.WriteString("It is your pull request: do it here, then commit and push to its branch (never force). ")
	}
	b.WriteString("Nothing is merged before panal's reviewer approves it.\n\n")
	b.WriteString("When you are done, once, run:\n\n" +
		"  panal role done --summary \"<what you did>\" [--learning \"<a rule so this does not happen again>\"]... [--topic git|code]\n\n" +
		"A --learning is a general rule every agent of this project should follow from now on (the lesson of what went wrong, not its fix); " +
		"the user may keep it in the instructions every new session receives. --topic says what it is about: git (branches, commits, pushes) or code. " +
		"Write in the language of the pull request.")
	if own {
		b.WriteString(" This session is closed after it.")
	}
	b.WriteString("\n")
	return b.String()
}

// roleDone is role.done: the caller's running role run ends.
func (s *Server) roleDone(caller *session.Session, p protocol.RoleDoneParams) (protocol.RoleRun, error) {
	if caller == nil {
		return protocol.RoleRun{}, errors.New("only a session doing a role's task can report it done")
	}
	var cur protocol.RoleRun
	s.roles.mu.Lock()
	for _, r := range s.roles.Runs {
		if r.SessionID == caller.ID && r.State == protocol.RoleRunRunning {
			cur = r
			break
		}
	}
	s.roles.mu.Unlock()
	if cur.ID == "" {
		return protocol.RoleRun{}, errors.New("this session has no role's task in progress")
	}
	summary := truncRunes(strings.TrimSpace(p.Summary), roleSummaryMax)
	if summary == "" {
		return protocol.RoleRun{}, errors.New("the summary is empty: say what you did")
	}
	topic := strings.TrimSpace(p.Topic)
	if topic != "" && topic != protocol.TopicGit && topic != protocol.TopicCode {
		return protocol.RoleRun{}, fmt.Errorf("--topic %q: git or code", topic)
	}
	learnings := cleanItems(p.Learnings)
	run, _, err := s.roles.update(cur.ID, func(r *protocol.RoleRun) {
		r.State, r.Summary, r.Learnings, r.Topic, r.DoneAt = protocol.RoleRunDone, summary, learnings, topic, time.Now().UTC()
	})
	if err != nil {
		s.log.Warn("roles.json", "err", err)
	}
	if proj, err := s.projects.Get(run.ProjectID); err == nil {
		s.addLearnings(proj, learnings, protocol.Learning{Number: run.Number, Role: run.Role, RoleRun: run.ID, Topic: topic})
		s.publishReview(proj.ID)
	}
	s.log.Info("role done", "role", run.Role, "pr", run.Number, "session", caller.ID, "learnings", len(learnings))
	if run.Own && s.sessionOrigin(caller.ID) == protocol.OriginRole {
		go s.closeRole(caller)
	}
	return run, nil
}

// closeRole ends a role's own session once it reported; its worktree
// stays (it is the pull request's).
func (s *Server) closeRole(sess *session.Session) {
	select {
	case <-time.After(reviewCloseDelay.get()):
	case <-s.stop:
		return
	}
	if _, err := s.kill(sess.ID); err != nil {
		s.log.Warn("close role", "id", sess.ID, "err", err)
	}
}

// roleRetry is role.retry: r runs again on the pull request (its runs
// there count no more).
func (s *Server) roleRetry(p protocol.RoleRetryParams) error {
	proj, err := s.projects.Get(p.ProjectID)
	if err != nil {
		return err
	}
	s.roles.mu.Lock()
	n := 0
	for i := range s.roles.Runs {
		r := &s.roles.Runs[i]
		if r.ProjectID == proj.ID && r.Role == p.Role && r.Number == p.Number && !r.Cleared && r.State != protocol.RoleRunSkipped {
			r.Cleared = true
			n++
		}
	}
	delete(s.roles.told, fmt.Sprintf("%s#%d %s", proj.ID, p.Number, p.Role))
	err = s.roles.saveLocked()
	s.roles.mu.Unlock()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("the %s role did not run on pull request #%d", p.Role, p.Number)
	}
	s.publishReview(proj.ID)
	return nil
}

// roleTrust is role.trust: proj's roles, as they are now, run.
func (s *Server) roleTrust(p protocol.RoleTrustParams) (protocol.ProjectRoles, error) {
	proj, err := s.projects.Get(p.ProjectID)
	if err != nil {
		return protocol.ProjectRoles{}, err
	}
	cfg, _, err := s.projectRoles(proj)
	if err != nil {
		return protocol.ProjectRoles{}, err
	}
	if len(cfg.Roles) == 0 {
		return protocol.ProjectRoles{}, errors.New("the project's .panal.yaml has no roles")
	}
	if err := s.trust.AllowRoles(proj.Path, repoconfig.RolesDigest(cfg.Roles)); err != nil {
		return protocol.ProjectRoles{}, err
	}
	s.log.Info("roles trusted", "project", proj.Name, "roles", len(cfg.Roles))
	s.publishReview(proj.ID)
	return s.roleList(protocol.RoleListParams{ProjectID: proj.ID})
}

// roleList is role.list.
func (s *Server) roleList(p protocol.RoleListParams) (protocol.ProjectRoles, error) {
	proj, err := s.projects.Get(p.ProjectID)
	if err != nil {
		return protocol.ProjectRoles{}, err
	}
	cfg, trusted, err := s.projectRoles(proj)
	if err != nil {
		return protocol.ProjectRoles{}, err
	}
	res := protocol.ProjectRoles{ProjectID: proj.ID, Path: cfg.Path, Roles: []protocol.RoleInfo{}, Errors: cfg.RoleErrors,
		Trusted: trusted, Runs: []protocol.RoleRun{}}
	for _, r := range cfg.Roles {
		res.Roles = append(res.Roles, protocol.RoleInfo{Name: r.Name, On: r.On, Task: r.Task, Agent: r.Agent, Attempts: r.Attempts})
	}
	s.roles.mu.Lock()
	for _, r := range s.roles.Runs {
		if r.ProjectID == proj.ID && r.State != protocol.RoleRunSkipped {
			res.Runs = append(res.Runs, r)
		}
	}
	s.roles.mu.Unlock()
	return res, nil
}

// itemRoles are the roles' latest runs on it, for the project's lists.
func (s *Server) itemRoles(projectID string, roles []repoconfig.Role, it protocol.ForgeProjectItem, merged bool) []protocol.ItemRole {
	var out []protocol.ItemRole
	for _, r := range roles {
		runs := s.roles.of(projectID, r.Name, it.PR.Number)
		n := used(runs)
		if n == 0 {
			continue
		}
		var last protocol.RoleRun
		for _, x := range runs {
			if x.State != protocol.RoleRunSkipped {
				last = x
				break
			}
		}
		key := roleMoment(r, it, merged)
		ir := protocol.ItemRole{Name: r.Name, State: last.State, SessionID: last.SessionID, Own: last.Own, Serves: last.Serves,
			Summary: last.Summary, Attempts: r.Attempts, Used: n}
		ir.GaveUp = gaveUpOn(r, runs, key)
		out = append(out, ir)
	}
	return out
}
