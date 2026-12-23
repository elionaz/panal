package hooks

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/elionaz/panal/internal/protocol"
)

// codex keeps each conversation in a rollout file,
// $CODEX_HOME/sessions/YYYY/MM/DD/rollout-<time>-<thread id>.jsonl, and
// writes a token_count event to it after each model response, with the
// plan's rate limits when the account has them:
//
//	{"timestamp":"…","type":"event_msg","payload":{"type":"token_count",
//	 "info":{…},"rate_limits":{"primary":{"used_percent":12.5,
//	 "window_minutes":300,"resets_at":1796493600},"secondary":{…}}}}
//
// When codex reports a turn's end (notify), panal reads the newest of those
// from the end of the file.

// codexTail is how much of the end of a rollout file is read.
const codexTail = 512 << 10

// CodexHome is $CODEX_HOME, else ~/.codex ("" without a home).
func CodexHome() string {
	if d := os.Getenv("CODEX_HOME"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// CodexRollout finds the rollout file of thread (a SessionRef id:
// letters, digits and dashes): today's and yesterday's folders first, then
// any day's.
func CodexRollout(home, thread string, now time.Time) string {
	if home == "" || thread == "" || strings.ContainsAny(thread, `/\*?[`) {
		return ""
	}
	name := "rollout-*-" + thread + ".jsonl"
	for _, day := range []time.Time{now, now.AddDate(0, 0, -1)} {
		if m, _ := filepath.Glob(filepath.Join(home, "sessions", day.Format("2006/01/02"), name)); len(m) > 0 {
			return m[len(m)-1]
		}
	}
	m, _ := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", name))
	if len(m) == 0 {
		return ""
	}
	return m[len(m)-1]
}

// CodexLatestUsage is the account's plan usage as codex last wrote it:
// from the newest rollout files of the last week's folders (the
// conversation that last talked to the model, whichever it was), stamped
// with when that file was last written. It lets a
// codex session show its plan limits before its first turn ends.
func CodexLatestUsage(home string, now time.Time) (protocol.Usage, bool) {
	if home == "" {
		return protocol.Usage{}, false
	}
	type file struct {
		path string
		mod  time.Time
	}
	var files []file
	for d := 0; d < 7; d++ {
		m, _ := filepath.Glob(filepath.Join(home, "sessions", now.AddDate(0, 0, -d).Format("2006/01/02"), "rollout-*.jsonl"))
		for _, p := range m {
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				files = append(files, file{p, st.ModTime()})
			}
		}
	}
	slices.SortFunc(files, func(a, b file) int { return b.mod.Compare(a.mod) })
	for i, f := range files {
		if i == codexLatestTries {
			break
		}
		if u, ok := CodexUsage(f.path); ok {
			u.At = f.mod.UTC() // when codex wrote it
			return u, true
		}
	}
	return protocol.Usage{}, false
}

// codexLatestTries is how many of the newest rollout files
// CodexLatestUsage reads (one without limits: an API key, an aborted
// conversation…).
const codexLatestTries = 8

type codexWindow struct {
	UsedPercent   *float64 `json:"used_percent"`
	WindowMinutes *int64   `json:"window_minutes"`
	ResetsAt      *int64   `json:"resets_at"`
}

type codexLine struct {
	Type    string `json:"type"`
	Payload struct {
		Type       string `json:"type"`
		RateLimits *struct {
			Primary   *codexWindow `json:"primary"`
			Secondary *codexWindow `json:"secondary"`
		} `json:"rate_limits"`
	} `json:"payload"`
}

func (w *codexWindow) window() *protocol.UsageWindow {
	if w == nil || w.UsedPercent == nil {
		return nil
	}
	out := &protocol.UsageWindow{UsedPct: *w.UsedPercent, Minutes: w.minutes()}
	if w.ResetsAt != nil && *w.ResetsAt > 0 {
		out.ResetsAt = time.Unix(*w.ResetsAt, 0).UTC()
	}
	return out
}

// minutes is the window's length, 0 when unknown.
func (w *codexWindow) minutes() int64 {
	if w == nil || w.WindowMinutes == nil {
		return 0
	}
	return *w.WindowMinutes
}

// CodexUsage is the newest plan usage in a rollout file's last codexTail
// bytes (ok false when there is none: no file, an API key without plan
// limits…). A window of up to a day is the short (5-hour) one, a longer
// one the long (weekly) one; of two such, the shorter is the short one.
// codex's plans: primary 300 minutes and secondary 10080 (Plus, Pro…),
// or only primary, 43200 (free).
func CodexUsage(path string) (protocol.Usage, bool) {
	f, err := os.Open(path)
	if err != nil {
		return protocol.Usage{}, false
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > codexTail {
		if _, err := f.Seek(-codexTail, io.SeekEnd); err != nil {
			return protocol.Usage{}, false
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, codexTail))
	if err != nil {
		return protocol.Usage{}, false
	}
	lines := bytes.Split(b, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if !bytes.Contains(l, []byte(`"token_count"`)) || !bytes.Contains(l, []byte(`"rate_limits"`)) {
			continue
		}
		var c codexLine
		if json.Unmarshal(l, &c) != nil || c.Type != "event_msg" || c.Payload.Type != "token_count" || c.Payload.RateLimits == nil {
			continue
		}
		short, long := codexWindows(c.Payload.RateLimits.Primary, c.Payload.RateLimits.Secondary)
		u := protocol.Usage{Agent: AgentCodex, FiveHour: short.window(), Weekly: long.window()}
		if u.FiveHour == nil && u.Weekly == nil {
			continue
		}
		return u, true
	}
	return protocol.Usage{}, false
}

// codexWindows places codex's two windows (either may be missing) as the
// short and the long one, by length when it is known.
func codexWindows(primary, secondary *codexWindow) (short, long *codexWindow) {
	const day = 24 * 60
	if primary != nil && primary.UsedPercent == nil {
		primary = nil
	}
	if secondary != nil && secondary.UsedPercent == nil {
		secondary = nil
	}
	switch {
	case primary != nil && secondary != nil:
		if p, s := primary.minutes(), secondary.minutes(); p > 0 && s > 0 && p > s {
			return secondary, primary
		}
		return primary, secondary
	case primary != nil:
		if primary.minutes() > day {
			return nil, primary
		}
		return primary, nil
	case secondary != nil:
		if m := secondary.minutes(); m > 0 && m <= day {
			return secondary, nil
		}
		return nil, secondary
	}
	return nil, nil
}
