package daemon

import (
	"math"
	"time"

	"github.com/elionaz/panal/internal/hooks"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/session"
	"github.com/elionaz/panal/internal/sessionstore"
	"github.com/elionaz/panal/internal/settings"
)

// What the agents report of their usage: Claude Code's status line hands
// panal's (`notify --statusline`) the session's cost and context and the
// plan's 5-hour and weekly windows; codex's turn-end hook reads its plan
// windows from the conversation's rollout file, and a codex session starts
// with the account's latest (codexStartUsage). Ignored with usage.enabled
// off. Kept in s.usage (under namesMu, a leaf lock) while the session is in
// the list, and in its sessions.json record (at most every
// usagePersistEvery, unless the plan windows changed, and when the daemon
// stops), so a restart shows it before the next report.

// usagePersistEvery is how often a session's changing cost or context is
// written to sessions.json (status lines report after every message).
const usagePersistEvery = time.Minute

// usageOn reports whether panal gathers the agents' usage (settings
// usage.enabled): Claude Code sessions get its status line, and reports
// are kept.
func (s *Server) usageOn() bool {
	st, _ := settings.Load(s.cfg.Paths.Settings())
	return st.Usage.Enabled
}

func (s *Server) sessionUsage(id string) *protocol.Usage {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	u, ok := s.usage[id]
	if !ok {
		return nil
	}
	return &u
}

// setUsage records what sess's agent reported; when what a UI shows
// changed, the UIs are told (session.usage).
func (s *Server) setUsage(sess *session.Session, u protocol.Usage) {
	u, ok := normUsage(u, time.Now().UTC())
	if !ok || !s.usageOn() {
		return
	}
	now := time.Now()
	s.namesMu.Lock()
	old, had := s.usage[sess.ID]
	s.usage[sess.ID] = u
	persist := !had || !samePlan(old, u) || now.Sub(s.usageAt[sess.ID]) >= usagePersistEvery
	if persist {
		s.usageAt[sess.ID] = now
	}
	s.namesMu.Unlock()
	s.notePlan(u)
	s.contextGuard(sess, u)
	if had && sameUsage(old, u) {
		return
	}
	if persist {
		s.persistUsage(sess.ID, u)
	}
	s.bus.publish(protocol.Event{Type: protocol.EventSessionUsage, SessionID: sess.ID, State: string(sess.State()),
		At: u.At, Usage: &u})
}

func (s *Server) forgetUsage(id string) {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	delete(s.usage, id)
	delete(s.usageAt, id)
}

// persistUsage writes u to id's record.
func (s *Server) persistUsage(id string, u protocol.Usage) {
	if err := s.store.Update(id, func(r *sessionstore.Record) bool {
		r.Usage = &u
		return true
	}); err != nil {
		s.log.Warn("sessions.json", "id", id, "err", err)
	}
}

// restoreUsage brings back what a restored session's record kept. A
// session resumed without its conversation (fresh, or resume_args) keeps
// only the plan windows: the cost and context were the old conversation's.
func (s *Server) restoreUsage(id string, u *protocol.Usage, conversation bool) {
	if u == nil || !s.usageOn() {
		return
	}
	k := *u
	if !conversation {
		k.CostUSD, k.ContextPct = nil, nil
	}
	if k.FiveHour == nil && k.Weekly == nil && k.CostUSD == nil && k.ContextPct == nil {
		s.forgetUsage(id)
		return
	}
	s.namesMu.Lock()
	s.usage[id] = k
	s.namesMu.Unlock()
	s.notePlan(k)
}

// codexStartUsage gives a codex session the account's plan usage as codex
// last wrote it (any conversation), unless it already has some: its own
// arrives at the end of its first turn.
func (s *Server) codexStartUsage(sess *session.Session) {
	if !s.usageOn() {
		return
	}
	u, ok := hooks.CodexLatestUsage(hooks.CodexHome(), time.Now())
	if !ok {
		return
	}
	if cur := s.sessionUsage(sess.ID); cur != nil && (cur.FiveHour != nil || cur.Weekly != nil) && !cur.At.IsZero() &&
		!cur.At.Before(time.Now().Add(-time.Minute)) {
		return // a fresh report of its own
	}
	s.setUsage(sess, u)
}

// samePlan reports whether a and b show the same plan windows.
func samePlan(a, b protocol.Usage) bool {
	a.CostUSD, a.ContextPct, b.CostUSD, b.ContextPct = nil, nil, nil, nil
	return sameUsage(a, b)
}

// normUsage keeps what is usable of a report (percentages in 0-100, a
// cost that is a number), stamped at now. ok is false when nothing is
// left.
func normUsage(u protocol.Usage, now time.Time) (protocol.Usage, bool) {
	out := protocol.Usage{Agent: u.Agent, At: now}
	if !hooks.Known(out.Agent) || out.Agent == "" || out.Agent == "none" {
		return protocol.Usage{}, false
	}
	out.FiveHour, out.Weekly = normWindow(u.FiveHour), normWindow(u.Weekly)
	if u.CostUSD != nil && !math.IsNaN(*u.CostUSD) && !math.IsInf(*u.CostUSD, 0) && *u.CostUSD >= 0 {
		c := *u.CostUSD
		out.CostUSD = &c
	}
	if p, ok := normPct(u.ContextPct); ok {
		out.ContextPct = &p
	}
	if out.FiveHour == nil && out.Weekly == nil && out.CostUSD == nil && out.ContextPct == nil {
		return protocol.Usage{}, false
	}
	return out, true
}

func normWindow(w *protocol.UsageWindow) *protocol.UsageWindow {
	if w == nil {
		return nil
	}
	p, ok := normPct(&w.UsedPct)
	if !ok {
		return nil
	}
	return &protocol.UsageWindow{UsedPct: p, ResetsAt: w.ResetsAt.UTC(), Minutes: max(w.Minutes, 0)}
}

func normPct(p *float64) (float64, bool) {
	if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return 0, false
	}
	return min(max(*p, 0), 100), true
}

// sameUsage reports whether a and b show the same (whole percentages,
// cents, reset times): status lines run after every message, the UIs only
// hear about a change.
func sameUsage(a, b protocol.Usage) bool {
	pct := func(p *float64) float64 {
		if p == nil {
			return -1
		}
		return math.Round(*p)
	}
	type shown struct {
		pct     float64
		resets  int64
		minutes int64
	}
	win := func(w *protocol.UsageWindow) shown {
		if w == nil {
			return shown{pct: -1}
		}
		s := shown{pct: math.Round(w.UsedPct), minutes: w.Minutes}
		if !w.ResetsAt.IsZero() {
			s.resets = w.ResetsAt.Unix()
		}
		return s
	}
	cents := func(c *float64) float64 {
		if c == nil {
			return -1
		}
		return math.Round(*c * 100)
	}
	return a.Agent == b.Agent && win(a.FiveHour) == win(b.FiveHour) && win(a.Weekly) == win(b.Weekly) &&
		cents(a.CostUSD) == cents(b.CostUSD) && pct(a.ContextPct) == pct(b.ContextPct)
}
