package notifycmd

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/elionaz/panal/internal/hooks"
	"github.com/elionaz/panal/internal/protocol"
)

// The status line panal gives Claude Code sessions (hooks.ClaudeSettings):
// Claude runs it after each assistant message with a JSON of the session's
// cost, context and plan limits on stdin. It reports that usage to the
// daemon and runs the user's own status line command with the same input,
// whose output is what Claude shows.

const (
	// statusReportTimeout bounds the report to the daemon: the user's
	// status line runs meanwhile, and a slow daemon only loses one report.
	statusReportTimeout = time.Second
	// statusCommandTimeout bounds the user's status line command (Claude
	// cancels a run that a newer one replaces anyway).
	statusCommandTimeout = 30 * time.Second
)

// statusPayload holds the fields used from Claude Code's status line JSON.
type statusPayload struct {
	Cwd       string `json:"cwd"`
	Workspace struct {
		CurrentDir string `json:"current_dir"`
		ProjectDir string `json:"project_dir"`
	} `json:"workspace"`
	Cost struct {
		TotalCostUSD *float64 `json:"total_cost_usd"`
	} `json:"cost"`
	ContextWindow struct {
		UsedPercentage *float64 `json:"used_percentage"`
	} `json:"context_window"`
	RateLimits struct {
		FiveHour *statusWindow `json:"five_hour"`
		SevenDay *statusWindow `json:"seven_day"`
	} `json:"rate_limits"`
}

type statusWindow struct {
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       *float64 `json:"resets_at"` // Unix seconds
}

func (w *statusWindow) window() *protocol.UsageWindow {
	if w == nil || w.UsedPercentage == nil {
		return nil
	}
	out := &protocol.UsageWindow{UsedPct: *w.UsedPercentage}
	if w.ResetsAt != nil && *w.ResetsAt > 0 {
		out.ResetsAt = time.Unix(int64(*w.ResetsAt), 0).UTC()
	}
	return out
}

// statusLineUsage is the usage in a status line payload (ok false when it
// has none, or isn't JSON).
func statusLineUsage(payload []byte) (protocol.Usage, bool) {
	var p statusPayload
	if json.Unmarshal(payload, &p) != nil {
		return protocol.Usage{}, false
	}
	u := protocol.Usage{Agent: hooks.AgentClaude, CostUSD: p.Cost.TotalCostUSD, ContextPct: p.ContextWindow.UsedPercentage,
		FiveHour: p.RateLimits.FiveHour.window(), Weekly: p.RateLimits.SevenDay.window()}
	if u.CostUSD == nil && u.ContextPct == nil && u.FiveHour == nil && u.Weekly == nil {
		return protocol.Usage{}, false
	}
	return u, true
}

// statusProjectDir is the folder whose .claude settings apply.
func statusProjectDir(payload []byte) string {
	var p statusPayload
	_ = json.Unmarshal(payload, &p)
	for _, d := range []string{p.Workspace.ProjectDir, p.Workspace.CurrentDir, p.Cwd} {
		if d != "" {
			return d
		}
	}
	d, _ := os.Getwd()
	return d
}

// runStatusLine is `notify --statusline`: it never fails (Claude would show
// the error in the status line); what it can't do it skips.
func runStatusLine(id, sock string, stdin io.Reader, stdout, stderr io.Writer) {
	if os.Getenv(hooks.EnvStatusLineChained) != "" {
		return // the user's status line called panal's again
	}
	payload, err := readBounded(stdin, hookTimeout)
	if err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		u, ok := statusLineUsage(payload)
		if id == "" || !ok {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), statusReportTimeout)
		defer cancel()
		_, _ = send(ctx, sock, protocol.NotifyParams{SessionID: id, Usage: &u})
	}()
	if cmd := hooks.UserStatusLineCommand(statusProjectDir(payload), hooks.ClaudeConfigDir()); cmd != "" {
		runUserStatusLine(cmd, payload, stdout, stderr)
	}
	<-done
}

// runUserStatusLine runs the user's status line command in a shell, with
// the same input; its output is the status line.
func runUserStatusLine(command string, payload []byte, stdout, stderr io.Writer) {
	ctx, cancel := context.WithTimeout(context.Background(), statusCommandTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	c.Stdin = bytes.NewReader(payload)
	c.Stdout, c.Stderr = stdout, stderr
	c.Env = append(os.Environ(), hooks.EnvStatusLineChained+"=1")
	_ = c.Run()
}
