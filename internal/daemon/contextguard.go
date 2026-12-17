package daemon

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/hooks"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/session"
	"github.com/elionaz/panal/internal/settings"
	"github.com/elionaz/panal/internal/status"
)

// The context guard (usage.context_guard): when a session's context window
// passes usage.context_threshold, panal warns (a notification) or, for a
// Claude Code session, types /compact once its turn ended: earlier than
// Claude's own automatic compaction, which comes near the limit and often
// in the middle of the work. Other agents are warned instead.
//
// /compact holds back like automatic delivery does: only idle at the
// prompt after a turn end, never over a draft or right after typing, and
// after the messages waiting for the session (they are delivered first). A
// crossing is acted on once: the context has to fall below the threshold
// again (a compaction does that) before it is guarded again.
//
// Whatever compacted it, a Claude conversation then gets the session's
// recap at its SessionStart (sessionRecap): its task, folder and branch,
// pull request and review, which a summary may have lost.

var (
	// ctxCompactDelay: how long after a turn ends /compact waits, so the
	// messages delivered at that moment (autoDelay) go first.
	ctxCompactDelay = newDur(2500 * time.Millisecond)
	// ctxRetry re-checks a /compact held by a draft or recent typing,
	// doubling up to ctxRetryMax.
	ctxRetry = newDur(5 * time.Second)
)

const ctxRetryMax = time.Minute

// compactLine is what the guard types: /compact with what to keep.
const compactLine = "/compact Keep the task, the decisions taken and why, the current state, and what is left to do."

// Context guard actions (Event.Source of EventSessionContext).
const (
	ctxWarned    = "warn"
	ctxCompacted = "compact"
)

type ctxGuard struct {
	mu   sync.Mutex
	over map[string]*ctxOver // session id → its context passed the threshold
}

// ctxOver is a session above the threshold, until it falls below.
type ctxOver struct {
	agent     string // the hook integration that reported it
	warned    bool
	compacted bool
	timer     *time.Timer
	retry     time.Duration
}

// guardMode is usage.context_guard and its threshold (off while usage is
// not gathered).
func (s *Server) guardMode() (string, int) {
	st, _ := settings.Load(s.cfg.Paths.Settings())
	if !st.Usage.Enabled {
		return settings.ContextGuardOff, 0
	}
	return st.Usage.ContextGuard, st.Usage.ContextThreshold
}

// contextGuard looks at a usage report of sess (one with its context).
func (s *Server) contextGuard(sess *session.Session, u protocol.Usage) {
	if u.ContextPct == nil {
		return
	}
	mode, threshold := s.guardMode()
	s.guard.mu.Lock()
	if s.guard.over == nil {
		s.guard.over = map[string]*ctxOver{}
	}
	o := s.guard.over[sess.ID]
	if mode == settings.ContextGuardOff || *u.ContextPct < float64(threshold) {
		if o != nil {
			if o.timer != nil {
				o.timer.Stop()
			}
			delete(s.guard.over, sess.ID)
		}
		s.guard.mu.Unlock()
		return
	}
	if o == nil {
		o = &ctxOver{}
		s.guard.over[sess.ID] = o
	}
	o.agent = u.Agent
	claude := mode == settings.ContextGuardCompact && o.agent == hooks.AgentClaude
	// A check already waiting (a turn end, a retry) is left alone: reports
	// come after every message.
	compact := claude && !o.compacted && o.timer == nil
	warn := !claude && !o.warned
	if warn {
		o.warned = true
	}
	s.guard.mu.Unlock()
	switch {
	case warn:
		s.contextWarn(sess, u)
	case compact:
		s.scheduleCompact(sess.ID, ctxCompactDelay.get())
	}
}

// forgetGuard drops what the guard keeps for session id (gone).
func (s *Server) forgetGuard(id string) {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	if o := s.guard.over[id]; o != nil && o.timer != nil {
		o.timer.Stop()
	}
	delete(s.guard.over, id)
}

// contextWarn tells the UIs (and, with none, the desktop) that sess's
// context passed the threshold.
func (s *Server) contextWarn(sess *session.Session, u protocol.Usage) {
	st, _ := settings.Load(s.cfg.Paths.Settings())
	pct := int(math.Round(*u.ContextPct))
	ev := protocol.Event{Type: protocol.EventSessionContext, SessionID: sess.ID, Source: ctxWarned, Raised: true,
		At: time.Now().UTC(), Usage: &u, ProjectName: s.projectName(sess.ProjectID, ""), ProfileID: sess.ProfileID,
		SessionName: s.sessionName(sess.ID), AttentionKind: "context",
		AttentionMessage: i18n.T(st.UI.Lang(), i18n.NotifyContextWarn, pct)}
	s.log.Info("context guard: warned", "session", sess.ID, "context", pct)
	s.bus.publish(ev)
	if s.bus.uiCount() == 0 {
		s.fallbackNotify(ev)
	}
}

// scheduleCompact checks session id for a /compact after delay (one check
// at a time; a new one replaces it). Nothing to do unless it is above the
// threshold and not compacted yet.
func (s *Server) scheduleCompact(id string, delay time.Duration) {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	o := s.guard.over[id]
	if o == nil || o.compacted || o.agent != hooks.AgentClaude {
		return
	}
	if o.timer != nil {
		o.timer.Stop()
	}
	var t *time.Timer
	t = time.AfterFunc(delay, func() {
		s.guard.mu.Lock()
		if s.guard.over[id] != o || o.timer != t {
			s.guard.mu.Unlock()
			return // gone, or replaced meanwhile
		}
		o.timer = nil
		s.guard.mu.Unlock()
		s.compactNow(id)
	})
	o.timer = t
}

// compactNow types /compact into session id if every condition holds.
func (s *Server) compactNow(id string) {
	sess, err := s.lookup(id)
	if err != nil {
		return
	}
	if mode, _ := s.guardMode(); mode != settings.ContextGuardCompact {
		return
	}
	s.guard.mu.Lock()
	o := s.guard.over[id]
	ok := o != nil && !o.compacted
	s.guard.mu.Unlock()
	if !ok {
		return
	}
	l := s.nudgeLockFor(id)
	l.Lock()
	defer l.Unlock()
	why := s.compactBlock(sess, l.last, l.compact)
	if why == "" {
		if err := s.typeLine(sess, compactLine); err != nil {
			if !errors.Is(err, errNudgeInterrupted) {
				s.log.Warn("context guard: /compact", "session", id, "err", err)
				return
			}
			why = holdTyping // the user's input goes first
		}
	}
	if why == holdDraft || why == holdTyping {
		s.guard.mu.Lock()
		o.retry = min(max(ctxRetry.get(), 2*o.retry), ctxRetryMax)
		d := o.retry
		s.guard.mu.Unlock()
		s.scheduleCompact(id, d)
		return
	}
	if why != "" {
		return // the next turn end checks again
	}
	l.compact = time.Now()
	s.guard.mu.Lock()
	o.compacted = true
	s.guard.mu.Unlock()
	u := s.sessionUsage(id)
	pct := 0.0
	if u != nil && u.ContextPct != nil {
		pct = *u.ContextPct
	}
	s.log.Info("context guard: compacted", "session", id, "context", int(math.Round(pct)))
	s.bus.publish(protocol.Event{Type: protocol.EventSessionContext, SessionID: id, Source: ctxCompacted,
		At: time.Now().UTC(), Usage: u})
}

// compactBlock is why sess can't get /compact now ("" when it can);
// lastNudge and lastCompact are when panal last typed into it.
func (s *Server) compactBlock(sess *session.Session, lastNudge, lastCompact time.Time) string {
	if sess.Suspended() {
		return "gone"
	}
	if isShell(sess) || !s.idleFromHooks(sess.ProfileID) {
		return "not claude"
	}
	if sess.State() != status.Idle {
		return "not idle"
	}
	// Its messages first: they will be delivered now, and the turn they
	// start ends in another chance.
	if s.autoDeliverBlock(sess, lastNudge) == "" {
		return "messages first"
	}
	if time.Since(lastNudge) < autoQuiet.get() || time.Since(lastCompact) < autoQuiet.get() {
		return holdTyping
	}
	if draft, at := sess.Draft(); draft {
		return holdDraft
	} else if !at.IsZero() && time.Since(at) < autoQuiet.get() {
		return holdTyping
	}
	return ""
}

// recapPromptMax bounds each prompt quoted in a recap (runes).
const recapPromptMax = 1500

// sessionRecap is what panal knows of sess, for a conversation that was
// just compacted ("" when nothing).
func (s *Server) sessionRecap(sess *session.Session) string {
	var lines []string
	if rec, ok := s.store.Get(sess.ID); ok && rec.Resume != nil && rec.Resume.Agent == hooks.AgentClaude {
		var ps []string
		for _, p := range hooks.Prompts(rec.Resume.TranscriptPath) {
			if !strings.HasPrefix(p, "[panal]") { // message nudges
				ps = append(ps, p)
			}
		}
		if len(ps) > 0 {
			lines = append(lines, "- The task, as your user first asked it:\n"+quoteBlock(truncRunes(ps[0], recapPromptMax)))
		}
		if len(ps) > 1 {
			lines = append(lines, "- Your user's latest prompt:\n"+quoteBlock(truncRunes(ps[len(ps)-1], recapPromptMax)))
		}
	}
	if g, ok := s.sessGitOf(sess.ID); ok && g.Dir != "" {
		gi := s.cachedGit(sess.ID)
		branch := g.Branch
		if gi != nil && gi.Head != "" {
			branch = gi.Head
		}
		where := "- You work in " + g.Dir
		if g.Mode == protocol.ModeWorktree {
			where += " (a git worktree of your own)"
		}
		if branch != "" {
			where += ", on branch " + branch
		}
		if g.Base != "" {
			where += ", based on " + g.Base
		}
		if gi != nil {
			where += fmt.Sprintf(": %d uncommitted files, %d commits ahead", gi.Uncommitted, gi.Ahead)
		}
		lines = append(lines, where+".")
	}
	if r, ok := s.reviews.find(func(r reviewRec) bool {
		return r.Author == sess.ID || r.Fixer == sess.ID || r.Reviewer == sess.ID
	}); ok {
		lines = append(lines, recapReview(r.Review, sess.ID))
	}
	if len(lines) == 0 {
		return ""
	}
	return "panal: your conversation was just compacted. What panal knows of this session, to check the summary against:\n" +
		strings.Join(lines, "\n")
}

// recapReview is the recap line of the latest review sessionID is part of.
func recapReview(r protocol.Review, sessionID string) string {
	pr := fmt.Sprintf("pull request #%d", r.Number)
	if r.URL != "" {
		pr += " (" + r.URL + ")"
	}
	if r.Reviewer == sessionID {
		return fmt.Sprintf("- You are panal's reviewer of %s, round %d.", pr, r.Round)
	}
	switch r.State {
	case protocol.ReviewRunning:
		return fmt.Sprintf("- Your work is %s; panal's reviewer is reviewing it (round %d).", pr, r.Round)
	case protocol.ReviewApproved:
		return fmt.Sprintf("- Your work is %s; panal's reviewer approved it (round %d).", pr, r.Round)
	case protocol.ReviewChanges:
		var b strings.Builder
		fmt.Fprintf(&b, "- Your work is %s; panal's reviewer asked for changes (round %d)", pr, r.Round)
		if len(r.Findings) > 0 {
			b.WriteString(":")
			for i, f := range r.Findings {
				if i == 5 {
					fmt.Fprintf(&b, "\n  - …and %d more", len(r.Findings)-i)
					break
				}
				b.WriteString("\n  - " + oneLine(f, 300))
			}
		} else {
			b.WriteString(".")
		}
		return b.String()
	}
	return fmt.Sprintf("- Your work is %s; its last review (round %d) ended without a verdict.", pr, r.Round)
}

// quoteBlock indents text as a Markdown quote.
func quoteBlock(text string) string {
	return "  > " + strings.ReplaceAll(strings.TrimSpace(text), "\n", "\n  > ")
}
