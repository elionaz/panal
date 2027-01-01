package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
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
	"github.com/elionaz/panal/internal/profile"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/session"
	"github.com/elionaz/panal/internal/settings"
)

// Reviews of pull requests (review.*). review.start opens a session of
// the user's own agents (a profile, so their plan and not an API key) in a
// new worktree at the pull request's head, with a first task panal writes:
// review the changes, then report with `panal review submit`. The verdict
// becomes a comment on the pull request and, when it asks for changes, a
// message to the session that worked on the branch. The reviewer session
// is then closed and its worktree removed. "Approved" is panal's own mark
// (the host does not let an account approve its own pull request).

const (
	// reviewKeep bounds the reviews kept (the newest).
	reviewKeep = 300
	// Bounds of a verdict: the summary, each finding or learning, and how
	// many of them.
	reviewSummaryMax = 16 << 10
	reviewItemMax    = 2000
	reviewItemsMax   = 40
	// reviewPriorMax bounds the earlier rounds' findings quoted in the
	// reviewer's task.
	reviewPriorMax = 8 << 10
)

// reviewCloseDelay is how long the reviewer session stays after its
// verdict (it may print a last line); tests shorten it.
var reviewCloseDelay = newDur(3 * time.Second)

// reviewRec is a review and what the daemon needs to post its comment.
type reviewRec struct {
	protocol.Review
	Dir       string `json:"dir"`
	RemoteURL string `json:"remoteUrl"`
	// HostStatus is the commit status last set on the host for it
	// (reviewblock.go): one left pending is set again at start.
	HostStatus string `json:"hostStatus,omitempty"`
}

type reviewBook struct {
	mu   sync.Mutex // a leaf lock
	path string
	list []reviewRec // newest first
}

func loadReviews(path string) *reviewBook {
	b := &reviewBook{path: path}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &b.list)
	}
	// A review still running when the daemon stopped has no reviewer any
	// more.
	for i := range b.list {
		if b.list[i].State == protocol.ReviewRunning {
			b.list[i].State, b.list[i].Error = protocol.ReviewFailed, "panal stopped during the review"
			b.list[i].DoneAt = time.Now().UTC()
		}
	}
	return b
}

// saveLocked writes the book; b.mu held.
func (b *reviewBook) saveLocked() error {
	data, err := json.MarshalIndent(b.list, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Replace(b.path, data, 0o600)
}

// update applies fn to review id and saves; false when there is none.
func (b *reviewBook) update(id string, fn func(r *reviewRec)) (reviewRec, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.list {
		if b.list[i].ID == id {
			fn(&b.list[i])
			return b.list[i], true, b.saveLocked()
		}
	}
	return reviewRec{}, false, nil
}

func (b *reviewBook) find(match func(r reviewRec) bool) (reviewRec, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, r := range b.list {
		if match(r) {
			return r, true
		}
	}
	return reviewRec{}, false
}

// all are the reviews that match, newest first.
func (b *reviewBook) all(match func(r reviewRec) bool) []reviewRec {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []reviewRec
	for _, r := range b.list {
		if match(r) {
			out = append(out, r)
		}
	}
	return out
}

// latest is the newest review of pull request number in projectID's
// repository. Reviews are of that repository only: none for one in a
// subfolder (repo), whose numbers are its own.
func (s *Server) latestReview(projectID, repo string, number int) *protocol.Review {
	if repo != "" {
		return nil
	}
	r, ok := s.reviews.find(func(r reviewRec) bool { return r.ProjectID == projectID && r.Number == number })
	if !ok {
		return nil
	}
	return &r.Review
}

func (s *Server) reviewList(p protocol.ReviewListParams) ([]protocol.Review, error) {
	if p.ProjectID != "" {
		proj, err := s.projects.Get(p.ProjectID)
		if err != nil {
			return nil, err
		}
		p.ProjectID = proj.ID
	}
	s.reviews.mu.Lock()
	defer s.reviews.mu.Unlock()
	out := []protocol.Review{}
	for _, r := range s.reviews.list {
		if p.ProjectID == "" || r.ProjectID == p.ProjectID {
			out = append(out, r.Review)
		}
	}
	return out, nil
}

// refProject is the project of a forge.* reference.
func (s *Server) refProject(ref protocol.ForgeRef) string {
	if ref.ProjectID != "" {
		if proj, err := s.projects.Get(ref.ProjectID); err == nil {
			return proj.ID
		}
		return ""
	}
	if ref.WorktreeID != "" {
		if rec, err := s.wts.Get(ref.WorktreeID); err == nil {
			return rec.ProjectID
		}
		return ""
	}
	if sess, err := s.lookup(ref.SessionID); err == nil {
		return sess.ProjectID
	}
	return ""
}

func (s *Server) publishReview(projectID string) {
	s.bus.publish(protocol.Event{Type: protocol.EventReview, ProjectID: projectID, At: time.Now().UTC()})
}

func (s *Server) reviewStart(p protocol.ReviewStartParams) (protocol.Review, error) {
	ctx, cancel := context.WithTimeout(s.bg, gitPushTO)
	defer cancel()
	projectID := s.refProject(p.ForgeRef)
	if projectID == "" {
		return protocol.Review{}, errors.New("no such session or worktree")
	}
	if p.SessionID != "" && s.sessionOrigin(p.SessionID) == protocol.OriginReviewer {
		return protocol.Review{}, errors.New("this session is a reviewer: review the session that worked on the branch")
	}
	proj, err := s.projects.Get(projectID)
	if err != nil {
		return protocol.Review{}, err
	}
	var t forgeTarget
	var pr *forge.PR
	author := p.SessionID
	if p.ProjectID != "" {
		// A pull request of the project's repository, whoever opened it.
		if p.Number <= 0 {
			return protocol.Review{}, errors.New("missing the pull request's number")
		}
		if p.Repo != "" {
			// The reviewer works in a worktree of the project's repository.
			return protocol.Review{}, fmt.Errorf("panal reviews the pull requests of the project's own repository, not of %s/", p.Repo)
		}
		if t, _, pr, err = s.projectPRTarget(ctx, proj, p.Number); err != nil {
			return protocol.Review{}, err
		}
		if o, ok := s.branchOwners(projectID, "")[pr.Head]; ok {
			author, t.g.WorktreeID = o.sessionID, o.worktreeID
		}
	} else {
		if t, err = s.forgeTarget(ctx, p.ForgeRef); err != nil {
			return protocol.Review{}, err
		}
		f, err := s.forgeFor(t)
		if err != nil {
			return protocol.Review{}, err
		}
		if pr, err = f.Status(ctx, t.branch); err != nil {
			return protocol.Review{}, err
		}
	}
	if pr == nil || (pr.State != forge.StateOpen && pr.State != forge.StateDraft) {
		return protocol.Review{}, apierr.New(apierr.ReviewNoPR, map[string]any{"branch": t.branch},
			"%s has no open pull request to review", t.branch)
	}
	head, err := s.reviewHead(ctx, t, pr)
	if err != nil {
		return protocol.Review{}, err
	}
	baseRef := t.baseRef
	if pr.Base != "" {
		if _, err := gitx.ResolveCommit(ctx, t.dir, t.remote+"/"+pr.Base); err == nil {
			baseRef = t.remote + "/" + pr.Base
		}
	}
	base, err := gitx.MergeBase(ctx, t.dir, baseRef, head)
	if err != nil || base == "" {
		return protocol.Review{}, fmt.Errorf("cannot find where %s branched off %s: %v", t.branch, baseRef, err)
	}

	// Who worked on it, and with which agent the reviewer runs by default.
	if author == "" && p.ProjectID == "" {
		if ids := s.sessionsIn(t.g); len(ids) > 0 {
			slices.Sort(ids)
			author = ids[0]
		}
	}
	// The model: the one asked for, else the project's reviewer's when it
	// runs that reviewer's agent, else the agent's default.
	prof, model := p.ProfileID, p.Model
	if prof == "" && author != "" {
		if sess, err := s.lookup(author); err == nil {
			prof = sess.ProfileID
		}
	}
	if cfg := s.reviewConfig(proj); prof == "" || (p.ProfileID == "" && model == "" && prof == cfg.Agent) {
		prof, model = cmpOr(prof, cfg.Agent), cmpOr(model, cfg.Model)
	}
	if prof == "" {
		return protocol.Review{}, errors.New("choose the agent that reviews it")
	}
	if model, err = profile.CheckModel(model); err != nil {
		return protocol.Review{}, err
	}

	rec := reviewRec{Dir: t.dir, RemoteURL: t.remoteURL, Review: protocol.Review{
		ID: newID(), ProjectID: projectID, Number: pr.Number, Title: pr.Title, URL: pr.URL,
		Branch: t.branch, Base: cmpOr(pr.Base, t.base), HeadSHA: head, Round: 1,
		Author: author, WorktreeID: t.g.WorktreeID, ProfileID: prof, Model: model,
		State: protocol.ReviewRunning, StartedAt: time.Now().UTC(),
	}}
	var prior []reviewRec
	s.reviews.mu.Lock()
	for _, r := range s.reviews.list {
		if r.ProjectID != projectID || r.Number != pr.Number {
			continue
		}
		if r.State == protocol.ReviewRunning {
			s.reviews.mu.Unlock()
			return protocol.Review{}, apierr.New(apierr.ReviewRunning, map[string]any{"number": pr.Number, "sessionId": r.Reviewer},
				"pull request #%d is already being reviewed", pr.Number)
		}
		prior = append(prior, r)
	}
	rec.Round = len(prior) + 1
	if len(prior) > 0 {
		rec.Serves = serves(prior[0].Review, author) // the latest
	}
	s.reviews.list = slices.Insert(s.reviews.list, 0, rec)
	if len(s.reviews.list) > reviewKeep {
		s.reviews.list = s.reviews.list[:reviewKeep]
	}
	_ = s.reviews.saveLocked()
	s.reviews.mu.Unlock()

	info, err := s.spawnWith(protocol.SpawnParams{
		ProjectID: projectID, ProfileID: prof, Mode: protocol.ModeWorktree,
		Branch: fmt.Sprintf("review/pr-%d-r%d", pr.Number, rec.Round), Base: head, SkipSetup: true,
		Prompt: reviewTask(rec.Review, base, prior, s.learningsWanted(projectID)), Model: model,
	}, spawnExtra{origin: protocol.OriginReviewer, started: func(id string) {
		// Before its process starts: its verdict can come at once.
		wt := ""
		if g := s.sessionGit(id); g != nil {
			wt = g.WorktreeID
		}
		if _, _, err := s.reviews.update(rec.ID, func(r *reviewRec) { r.Reviewer, r.ReviewerWT = id, wt }); err != nil {
			s.log.Warn("reviews.json", "err", err)
		}
	}})
	if err != nil {
		s.reviews.mu.Lock()
		s.reviews.list = slices.DeleteFunc(s.reviews.list, func(r reviewRec) bool { return r.ID == rec.ID })
		_ = s.reviews.saveLocked()
		s.reviews.mu.Unlock()
		return protocol.Review{}, err
	}
	_, _ = s.rename(protocol.RenameParams{SessionID: info.ID, Name: fmt.Sprintf("review #%d", pr.Number)})
	got, _, err := s.reviews.update(rec.ID, func(r *reviewRec) { r.Reviewer, r.ReviewerWT = info.ID, info.WorktreeID })
	if err != nil {
		s.log.Warn("reviews.json", "err", err)
	}
	if got.ID != "" {
		go s.reviewStatus(got.ID)
	}
	s.log.Info("review started", "id", rec.ID, "pr", pr.Number, "head", head, "round", rec.Round, "reviewer", info.ID, "profile", prof, "model", model)
	s.publishReview(projectID)
	if sess, err := s.lookup(info.ID); err == nil {
		go s.watchReviewer(rec.ID, sess)
	}
	return got.Review, nil
}

// reviewHead is the commit the pull request is at, fetched when this
// repository does not have it yet.
func (s *Server) reviewHead(ctx context.Context, t forgeTarget, pr *forge.PR) (string, error) {
	if pr.HeadSHA == "" {
		return gitx.ResolveCommit(ctx, t.dir, "refs/heads/"+t.branch)
	}
	if c, err := gitx.ResolveCommit(ctx, t.dir, pr.HeadSHA+"^{commit}"); err == nil {
		return c, nil
	}
	if err := gitx.Fetch(ctx, t.dir, t.remote, pr.Head); err != nil {
		return "", fmt.Errorf("fetch the pull request's branch: %w", err)
	}
	c, err := gitx.ResolveCommit(ctx, t.dir, pr.HeadSHA+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("the pull request's head %s is not in this repository", short(pr.HeadSHA))
	}
	return c, nil
}

func short(sha string) string { return sha[:min(len(sha), 7)] }

// reviewTask is the reviewer's first task.
func reviewTask(r protocol.Review, base string, prior []reviewRec, learnings bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are reviewing pull request #%d %q (%s), branch %s into %s, at commit %s, checked out in this folder.\n\n",
		r.Number, r.Title, r.URL, r.Branch, r.Base, r.HeadSHA)
	fmt.Fprintf(&b, "See the changes with `git diff %s...HEAD` and `git log %s..HEAD`; read the code around them as needed. "+
		"Look for bugs, missing tests, security problems and anything against the project's conventions and instructions. "+
		"You may run its tests and checks.\n\n", base, base)
	b.WriteString("Rules: do not commit, push, merge or comment on the pull request yourself, and do not change files outside this folder: panal does all of that with your verdict.\n\n")
	if len(prior) > 0 {
		b.WriteString("Earlier reviews of this pull request (check that what they asked for was done):\n")
		var q strings.Builder
		for _, p := range prior {
			fmt.Fprintf(&q, "- Round %d (%s, commit %s): %s\n", p.Round, p.State, short(p.HeadSHA), oneLine(p.Summary, 300))
			for _, f := range p.Findings {
				fmt.Fprintf(&q, "  - %s\n", oneLine(f, 300))
			}
		}
		b.WriteString(truncRunes(q.String(), reviewPriorMax))
		b.WriteString("\n")
	}
	learn, learnHow := "", ""
	if learnings {
		learn = " [--learning \"<a lesson for every agent of this project>\"]..."
		learnHow = "Add a --learning only for a general rule a future agent should follow in this project (not about this pull request alone); " +
			"the user may keep it in the instructions every session of the project receives. "
	}
	b.WriteString("When you are done, report your verdict, once, with:\n\n" +
		"  panal review submit --verdict approve|changes --summary \"<what you checked and what you found>\" " +
		"[--finding \"<a change that must be made>\"]..." + learn + "\n\n" +
		"Use --verdict changes with one --finding per required change (file and line when it helps); approve when nothing must change. " +
		learnHow + "Write in the language of the pull request. This session is closed after the verdict.\n")
	return b.String()
}

// learningsWanted: the project takes learnings from its reviewers.
func (s *Server) learningsWanted(projectID string) bool {
	proj, err := s.projects.Get(projectID)
	return err == nil && s.reviewConfig(proj).Learnings != project.LearningsOff
}

func oneLine(s string, n int) string {
	return truncRunes(strings.Join(strings.Fields(s), " "), n)
}

// watchReviewer marks review id failed when its session ends without a
// verdict.
func (s *Server) watchReviewer(id string, sess *session.Session) {
	select {
	case <-sess.Done():
	case <-s.stop:
		return
	}
	r, ok, err := s.reviews.update(id, func(r *reviewRec) {
		if r.State == protocol.ReviewRunning {
			r.State, r.Error, r.DoneAt = protocol.ReviewFailed, "the reviewer ended without a verdict", time.Now().UTC()
		}
	})
	if err != nil {
		s.log.Warn("reviews.json", "err", err)
	}
	if ok && r.State == protocol.ReviewFailed && r.Error == "the reviewer ended without a verdict" {
		s.log.Info("review failed", "id", id, "reason", r.Error)
		go s.reviewStatus(id)
		s.publishReview(r.ProjectID)
		if proj, err := s.projects.Get(r.ProjectID); err == nil {
			s.reviewNotify(proj, i18n.ReviewNotifyFailed, r.Number, r.Round)
		}
	}
}

// handleReview serves review.submit (it needs the caller).
func (s *Server) handleReview(conn net.Conn, req protocol.Request) (any, error) {
	if req.Method == protocol.MethodRoleDone {
		p, err := decode[protocol.RoleDoneParams](req.Params)
		if err != nil {
			return nil, err
		}
		return s.roleDone(s.callerSession(conn, req), p)
	}
	p, err := decode[protocol.ReviewSubmitParams](req.Params)
	if err != nil {
		return nil, err
	}
	return s.reviewSubmit(s.callerSession(conn, req), p)
}

func cleanItems(in []string) []string {
	var out []string
	for _, x := range in {
		if x = strings.TrimSpace(x); x != "" && len(out) < reviewItemsMax {
			out = append(out, truncRunes(x, reviewItemMax))
		}
	}
	return out
}

func (s *Server) reviewSubmit(caller *session.Session, p protocol.ReviewSubmitParams) (protocol.Review, error) {
	if caller == nil {
		return protocol.Review{}, apierr.New(apierr.ReviewNotReviewer, nil, "only a reviewer session started by panal can submit a review")
	}
	cur, ok := s.reviews.find(func(r reviewRec) bool { return r.Reviewer == caller.ID && r.State == protocol.ReviewRunning })
	if !ok {
		return protocol.Review{}, apierr.New(apierr.ReviewNotReviewer, nil, "this session has no review in progress")
	}
	var state string
	switch p.Verdict {
	case protocol.VerdictApprove:
		state = protocol.ReviewApproved
	case protocol.VerdictChanges:
		state = protocol.ReviewChanges
	default:
		return protocol.Review{}, fmt.Errorf("unknown verdict %q (approve or changes)", p.Verdict)
	}
	summary := truncRunes(strings.TrimSpace(p.Summary), reviewSummaryMax)
	if summary == "" {
		return protocol.Review{}, errors.New("the summary is empty: say what you checked and what you found")
	}
	findings := cleanItems(p.Findings)
	if state == protocol.ReviewChanges && len(findings) == 0 {
		return protocol.Review{}, errors.New("--verdict changes needs at least one --finding")
	}
	r, _, err := s.reviews.update(cur.ID, func(r *reviewRec) {
		if r.State != protocol.ReviewRunning {
			return
		}
		r.State, r.Summary, r.Findings, r.Learnings = state, summary, findings, cleanItems(p.Learnings)
		r.DoneAt = time.Now().UTC()
	})
	if err != nil {
		s.log.Warn("reviews.json", "err", err)
	}
	if r.State != state || r.Summary != summary {
		return protocol.Review{}, apierr.New(apierr.ReviewNotReviewer, nil, "this session has no review in progress")
	}
	s.log.Info("review submitted", "id", r.ID, "pr", r.Number, "verdict", p.Verdict, "findings", len(findings), "learnings", len(r.Learnings))

	var warns []string
	if err := s.reviewComment(r); err != nil {
		warns = append(warns, "comment on the pull request: "+err.Error())
	}
	// The changes go to the session that worked on it; with none (it
	// ended, or someone opened it outside panal), a new one may make them
	// (reviewfix.go), else the comment is all.
	fix := false
	if state == protocol.ReviewChanges {
		err := errNoAuthor
		if r.Author != "" || r.WorktreeID != "" {
			err = s.reviewTellAuthor(caller, r)
		}
		if proj, perr := s.projects.Get(r.ProjectID); errors.Is(err, errNoAuthor) && perr == nil && s.reviewConfig(proj).Fix == project.FixAuto {
			fix, err = true, nil
		}
		if err != nil && (r.Author != "" || r.WorktreeID != "") {
			warns = append(warns, "tell the session: "+err.Error())
		}
	}
	if len(warns) > 0 {
		w := strings.Join(warns, "; ")
		s.log.Warn("review", "id", r.ID, "warning", w)
		r, _, _ = s.reviews.update(r.ID, func(r *reviewRec) { r.Warning = w })
	}
	s.publishReview(r.ProjectID)
	if proj, err := s.projects.Get(r.ProjectID); err == nil {
		s.reviewLearnings(proj, r)
		key := i18n.ReviewNotifyApproved
		if state == protocol.ReviewChanges {
			key = i18n.ReviewNotifyChanges
		}
		s.reviewNotify(proj, key, r.Number, r.Round)
	}
	if fix {
		go s.reviewAutoFix(r)
	}
	go s.reviewStatus(r.ID)
	go s.closeReviewer(caller)
	return r.Review, nil
}

// reviewComment posts the verdict on the pull request.
func (s *Server) reviewComment(r reviewRec) error {
	ctx, cancel := context.WithTimeout(s.bg, gitPushTO)
	defer cancel()
	f, err := forge.For(r.RemoteURL, r.Dir, s.cfg.SearchPath())
	if err != nil {
		return err
	}
	return f.Comment(ctx, r.Number, s.reviewBody(r))
}

func (s *Server) lang() i18n.Lang {
	st, _ := settings.Load(s.cfg.Paths.Settings())
	return st.UI.Lang()
}

// reviewBody is the comment with a verdict.
func (s *Server) reviewBody(r reviewRec) string {
	l := s.lang()
	key := i18n.ReviewApproved
	if r.State == protocol.ReviewChanges {
		key = i18n.ReviewChanges
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### %s\n\n%s\n", i18n.T(l, key, r.Round), r.Summary)
	if len(r.Findings) > 0 {
		fmt.Fprintf(&b, "\n**%s**\n\n", i18n.T(l, i18n.ReviewFindings))
		for _, f := range r.Findings {
			fmt.Fprintf(&b, "- %s\n", f)
		}
	}
	agent := r.ProfileID
	if prof, err := s.resolveLaunch(r.ProfileID); err == nil && prof.prof.Name != "" {
		agent = prof.prof.Name
	}
	if r.Model != "" {
		agent += " · " + r.Model
	}
	fmt.Fprintf(&b, "\n<sub>%s</sub>\n", i18n.T(l, i18n.ReviewFooter, short(r.HeadSHA), agent))
	return b.String()
}

// reviewTellAuthor sends the findings to the session that worked on the
// branch (or another live one in its worktree).
func (s *Server) reviewTellAuthor(from *session.Session, r reviewRec) error {
	var to *session.Session
	if sess, err := s.lookup(r.Author); err == nil && !sess.Suspended() && sess.Alive() {
		to = sess
	} else if r.WorktreeID != "" {
		if id := s.liveSessionIn(r.WorktreeID); id != "" {
			to, _ = s.lookup(id)
		}
	}
	if to == nil {
		return errNoAuthor
	}
	if !s.messagesEnabled() {
		return errors.New("messages between sessions are off (Settings › Messages)")
	}
	l := s.lang()
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", i18n.T(l, i18n.ReviewTellAuthor, r.Number, r.Round, r.URL))
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "- %s\n", f)
	}
	fmt.Fprintf(&b, "\n%s\n\n%s", r.Summary, i18n.T(l, i18n.ReviewTellAuthorEnd))
	m, err := s.mail.Add(mailbox.Message{ProjectID: to.ProjectID, From: from.ID, FromName: s.displayName(from),
		To: to.ID, ToName: s.displayName(to), Body: b.String(), Held: !s.messagesAuto(to.ProjectID)})
	if err != nil {
		return err
	}
	s.publishMessages(to.ProjectID, to.ID)
	s.bus.publish(protocol.Event{Type: protocol.EventMessageSent, ProjectID: to.ProjectID, SessionID: to.ID,
		MsgID: m.ID, MsgFrom: m.From, MsgFromName: m.FromName, MsgTo: m.To, MsgToName: m.ToName,
		MsgExcerpt: excerpt(m.Body), MsgHeld: m.Held, At: m.At})
	return nil
}

// closeReviewer ends the reviewer session once it has given its verdict,
// and removes its worktree.
func (s *Server) closeReviewer(sess *session.Session) {
	worktreeID := ""
	if g := s.sessionGit(sess.ID); g != nil && g.Mode == protocol.ModeWorktree {
		worktreeID = g.WorktreeID
	}
	select {
	case <-time.After(reviewCloseDelay.get()):
	case <-s.stop:
		return
	}
	if _, err := s.kill(sess.ID); err != nil {
		s.log.Warn("close reviewer", "id", sess.ID, "err", err)
		return
	}
	select {
	case <-sess.Done():
	case <-time.After(s.cfg.KillGrace + 10*time.Second):
		s.log.Warn("close reviewer: still running", "id", sess.ID)
		return
	case <-s.stop:
		return
	}
	_, _ = s.kill(sess.ID) // exited: removes it
	if worktreeID == "" {
		return
	}
	rec, err := s.wts.Get(worktreeID)
	if err != nil {
		return
	}
	if id := s.liveSessionIn(worktreeID); id != "" {
		return // the user opened something there
	}
	s.discardWorktree(rec)
	s.publishWorktrees(rec.ProjectID)
}

// serves: whom a new round's author works for, from the latest round
// before it: a fixer works for the session that worked on the pull request
// (its round's author, or the one that author served).
func serves(latest protocol.Review, author string) string {
	who := ""
	switch {
	case author == "":
	case latest.Fixer == author:
		who = cmpOr(latest.Serves, latest.Author)
	case latest.Author == author:
		who = latest.Serves
	}
	if who == author {
		return ""
	}
	return who
}
