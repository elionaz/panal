package daemon

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/atomicfile"
	"github.com/elionaz/panal/internal/hooks"
	"github.com/elionaz/panal/internal/protocol"
)

// Plan usage per agent (usage.plans): the plan's limit windows belong to
// the agent's account, not to one session, so the newest an agent's
// sessions reported is kept here too, and in usage-plans.json: the strip
// at the foot of the sidebar still shows it once the last session of that
// agent is gone, and after a restart. usage.plans with Refresh reads codex's
// latest again from its rollout files (Claude's only comes with a status
// line); nothing asks the model, so it spends no quota.

type planBook struct {
	mu   sync.Mutex // a leaf lock
	path string
	by   map[string]protocol.Usage // agent → its plan windows (no cost, no context)
}

func loadPlans(path string) *planBook {
	b := &planBook{path: path, by: map[string]protocol.Usage{}}
	var list []protocol.Usage
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &list) == nil {
		for _, u := range list {
			if u, ok := planOnly(u); ok {
				b.by[u.Agent] = u
			}
		}
	}
	return b
}

func (b *planBook) saveLocked() error {
	list := make([]protocol.Usage, 0, len(b.by))
	for _, u := range b.by {
		list = append(list, u)
	}
	slices.SortFunc(list, func(x, y protocol.Usage) int { return strings.Compare(x.Agent, y.Agent) })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Replace(b.path, data, 0o600)
}

// planOnly is u's plan windows (ok false when it has none or no agent).
func planOnly(u protocol.Usage) (protocol.Usage, bool) {
	if u.Agent == "" || (u.FiveHour == nil && u.Weekly == nil) {
		return protocol.Usage{}, false
	}
	return protocol.Usage{Agent: u.Agent, FiveHour: u.FiveHour, Weekly: u.Weekly, At: u.At}, true
}

// notePlan keeps u's plan windows as its agent's when they are newer than
// the kept ones; when what they show changed, it is saved and the UIs are
// told (usage.plans.changed).
func (s *Server) notePlan(u protocol.Usage) {
	p, ok := planOnly(u)
	if !ok {
		return
	}
	s.plans.mu.Lock()
	old, had := s.plans.by[p.Agent]
	if had && p.At.Before(old.At) {
		s.plans.mu.Unlock()
		return
	}
	s.plans.by[p.Agent] = p
	changed := !had || !samePlan(old, p)
	var err error
	if changed {
		err = s.plans.saveLocked()
	}
	s.plans.mu.Unlock()
	if err != nil {
		s.log.Warn("usage plans", "err", err)
	}
	if changed {
		s.bus.publish(protocol.Event{Type: protocol.EventUsagePlans, At: time.Now().UTC()})
	}
}

// usagePlans is the newest plan usage of each agent, by agent name,
// without windows that already started over. With Refresh, codex's is
// read again from its rollout files first.
func (s *Server) usagePlans(p protocol.UsagePlansParams) (protocol.UsagePlansResult, error) {
	out := protocol.UsagePlansResult{Plans: []protocol.Usage{}}
	if !s.usageOn() {
		return out, nil
	}
	if p.Refresh {
		if u, ok := hooks.CodexLatestUsage(hooks.CodexHome(), time.Now()); ok {
			// Stamped with when codex wrote it, not now: it may be days old,
			// and a session's newer report is not replaced by it.
			if n, ok := normUsage(u, cmpTime(u.At, time.Now().UTC())); ok {
				s.notePlan(n)
			}
		}
	}
	now := time.Now()
	s.plans.mu.Lock()
	for _, u := range s.plans.by {
		u.FiveHour, u.Weekly = liveWindow(u.FiveHour, now), liveWindow(u.Weekly, now)
		if u.FiveHour != nil || u.Weekly != nil {
			out.Plans = append(out.Plans, u)
		}
	}
	s.plans.mu.Unlock()
	slices.SortFunc(out.Plans, func(x, y protocol.Usage) int { return strings.Compare(x.Agent, y.Agent) })
	return out, nil
}

// liveWindow is w, unless it already started over (what it says is old).
func liveWindow(w *protocol.UsageWindow, now time.Time) *protocol.UsageWindow {
	if w == nil || (!w.ResetsAt.IsZero() && !w.ResetsAt.After(now)) {
		return nil
	}
	return w
}

// cmpTime is t, or def when t is zero.
func cmpTime(t, def time.Time) time.Time {
	if t.IsZero() {
		return def
	}
	return t
}
