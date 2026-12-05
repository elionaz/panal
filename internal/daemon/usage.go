package daemon

import (
	"math"
	"time"

	"github.com/elionaz/panal/internal/hooks"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/session"
	"github.com/elionaz/panal/internal/settings"
)

// What the agents report of their usage: Claude Code's status line hands
// panal's (`notify --statusline`) the session's cost and context and the
// plan's 5-hour and weekly windows; codex's turn-end hook reads its plan
// windows from the conversation's rollout file. Ignored with usage.enabled
// off. Kept in s.usage (under namesMu, a leaf lock) while the session is in
// the list; not persisted: the next report brings it back after a restart.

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
	s.namesMu.Lock()
	old, had := s.usage[sess.ID]
	s.usage[sess.ID] = u
	s.namesMu.Unlock()
	if had && sameUsage(old, u) {
		return
	}
	s.bus.publish(protocol.Event{Type: protocol.EventSessionUsage, SessionID: sess.ID, State: string(sess.State()),
		At: u.At, Usage: &u})
}

func (s *Server) forgetUsage(id string) {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	delete(s.usage, id)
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
