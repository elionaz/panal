package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"text/tabwriter"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/protocol"
)

// cmdUsage prints what the agents reported of their usage: each account's
// plan limits (the newest report per agent, kept by the daemon once its
// sessions are gone) and each session's context and cost. --refresh reads
// what the agents wrote on disk again first (codex's rollout files).
func cmdUsage(ctx context.Context, c *client.Client, args []string) error {
	refresh := false
	for _, a := range args {
		switch a {
		case "--refresh":
			refresh = true
		default:
			return fmt.Errorf("usage: panal usage [--refresh]")
		}
	}
	ss, err := c.Sessions(ctx)
	if err != nil {
		return err
	}
	kept, err := c.UsagePlans(ctx, refresh)
	if err != nil {
		// An older daemon doesn't know usage.plans: its sessions' reports
		// only (and --refresh can't be done: said so).
		if code, _, _ := apierr.Code(err); code != apierr.UnknownMethod {
			return err
		}
		if refresh {
			fmt.Fprintln(os.Stderr, "panal: this daemon can't read the usage again (--refresh); restart it to update it")
		}
	}
	return writeUsage(os.Stdout, ss, kept, time.Now())
}

func writeUsage(out io.Writer, ss []protocol.SessionInfo, kept []protocol.Usage, now time.Time) error {
	plans := map[string]protocol.Usage{}
	var withUsage []protocol.SessionInfo
	reports := slices.Clone(kept)
	for _, s := range ss {
		if s.Usage != nil {
			withUsage = append(withUsage, s)
			reports = append(reports, *s.Usage)
		}
	}
	for _, u := range reports {
		five, week := liveWindow(u.FiveHour, now), liveWindow(u.Weekly, now)
		if five == nil && week == nil {
			continue
		}
		if p, ok := plans[u.Agent]; ok && !u.At.After(p.At) {
			continue
		}
		plans[u.Agent] = protocol.Usage{Agent: u.Agent, FiveHour: five, Weekly: week, At: u.At}
	}
	if len(withUsage) == 0 && len(plans) == 0 {
		_, err := fmt.Fprintln(out, "No usage reported yet. Claude Code sessions report theirs after their first reply, codex and opencode ones after their first turn (usage.enabled).")
		return err
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	if len(plans) > 0 {
		fmt.Fprintln(w, "AGENT\t5-HOUR\tWEEKLY\tREPORTED")
		for _, a := range slices.Sorted(maps.Keys(plans)) {
			p := plans[a]
			fmt.Fprintf(w, "%s\t%s\t%s\t%s ago\n", a, windowCol(p.FiveHour, 5*60, now), windowCol(p.Weekly, 7*24*60, now), ago(now.Sub(p.At)))
		}
		fmt.Fprintln(w)
	}
	if len(withUsage) == 0 {
		return w.Flush()
	}
	fmt.Fprintln(w, "SESSION\tNAME\tAGENT\tCONTEXT\tCOST")
	for _, s := range withUsage {
		u := s.Usage
		ctxCol, cost := "-", "-"
		if u.ContextPct != nil {
			ctxCol = fmt.Sprintf("%.0f%%", *u.ContextPct)
		}
		if u.CostUSD != nil {
			cost = fmt.Sprintf("$%.2f", *u.CostUSD)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", s.ID, cmp.Or(s.Name, s.ProfileID), u.Agent, ctxCol, cost)
	}
	return w.Flush()
}

// liveWindow is w, unless it already started over.
func liveWindow(w *protocol.UsageWindow, now time.Time) *protocol.UsageWindow {
	if w == nil || (!w.ResetsAt.IsZero() && !w.ResetsAt.After(now)) {
		return nil
	}
	return w
}

// windowCol is "63% (resets in 2h10m)", "-" without a window; a window
// that isn't usual minutes long says how long it is: "4% of 30d (…)".
func windowCol(w *protocol.UsageWindow, usual int64, now time.Time) string {
	if w == nil {
		return "-"
	}
	s := fmt.Sprintf("%.0f%%", math.Round(w.UsedPct))
	if w.Minutes > 0 && w.Minutes != usual {
		s += " of " + span(w.Minutes)
	}
	if !w.ResetsAt.IsZero() {
		// Rounded up to the minute, like the app: "2h10m", not "2h09m".
		left := (w.ResetsAt.Sub(now) + time.Minute - 1).Truncate(time.Minute)
		s += fmt.Sprintf(" (resets in %s)", ago(left))
	}
	return s
}

// ago is a duration rounded for reading: 45s, 12m, 2h10m, 3d4h.
func ago(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
}

// span is a window's length: 30d, 5h, 90m.
func span(minutes int64) string {
	switch {
	case minutes%(24*60) == 0:
		return fmt.Sprintf("%dd", minutes/(24*60))
	case minutes%60 == 0:
		return fmt.Sprintf("%dh", minutes/60)
	}
	return fmt.Sprintf("%dm", minutes)
}
