package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Claude Code runs a status line command after each assistant message (and
// a few other moments), handing it a JSON with the session's cost, context
// and plan usage limits. panal's status line (`notify --statusline`)
// reports that usage to the daemon and then runs the user's own status line
// command, so what the user sees doesn't change. A --settings statusLine
// replaces the user's, so its display options are carried over from the
// user's settings.

// StatusLine is panal's status line for Claude Code: the display options
// copied from the user's own (nil when unset).
type StatusLine struct {
	Padding         *int
	RefreshInterval *int
}

// EnvStatusLineChained is set for the user's status line command that
// panal's runs, so a status line that ends up calling panal's again stops
// there.
const EnvStatusLineChained = "PANAL_STATUSLINE_CHAINED"

// statusLineCommand is `<exe> notify [--sock S] --statusline`.
func statusLineCommand(exe, sock string) string {
	var parts []string
	for _, a := range notifyArgv(exe, sock) {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ") + " --statusline"
}

// ClaudeConfigDir is Claude Code's configuration folder: $CLAUDE_CONFIG_DIR,
// else ~/.claude ("" when there is no home).
func ClaudeConfigDir() string {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// claudeStatusLine is the statusLine of a Claude Code settings file.
type claudeStatusLine struct {
	Type            string `json:"type"`
	Command         string `json:"command"`
	Padding         *int   `json:"padding"`
	RefreshInterval *int   `json:"refreshInterval"`
}

// readStatusLine is the statusLine of the settings file at path (ok false
// when the file has none, or isn't readable).
func readStatusLine(path string) (claudeStatusLine, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return claudeStatusLine{}, false
	}
	var f struct {
		StatusLine *claudeStatusLine `json:"statusLine"`
	}
	if json.Unmarshal(b, &f) != nil || f.StatusLine == nil {
		return claudeStatusLine{}, false
	}
	return *f.StatusLine, true
}

// userStatusLine is panal's status line with the display options of the
// user's own (from configDir's settings.json).
func userStatusLine(configDir string) *StatusLine {
	sl := &StatusLine{}
	if configDir == "" {
		return sl
	}
	if u, ok := readStatusLine(filepath.Join(configDir, "settings.json")); ok {
		sl.Padding, sl.RefreshInterval = u.Padding, u.RefreshInterval
	}
	return sl
}

// UserStatusLineCommand is the status line command the user set for a
// Claude Code session in projectDir, in Claude's order: the project's local
// settings, the project's shared settings, then the user's (configDir). ""
// when none sets a command.
func UserStatusLineCommand(projectDir, configDir string) string {
	var files []string
	if projectDir != "" {
		files = append(files,
			filepath.Join(projectDir, ".claude", "settings.local.json"),
			filepath.Join(projectDir, ".claude", "settings.json"))
	}
	if configDir != "" {
		files = append(files, filepath.Join(configDir, "settings.json"))
	}
	for _, f := range files {
		if sl, ok := readStatusLine(f); ok {
			if sl.Type != "" && sl.Type != "command" {
				return ""
			}
			return strings.TrimSpace(sl.Command)
		}
	}
	return ""
}
