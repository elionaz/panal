package hooks

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Commands an agent hands the user at the end of a turn: the shell blocks
// of its last message (Claude's Stop, codex's agent-turn-complete), which
// the app offers to paste into a shell session. Nothing here runs them.

// Suggested-command limits.
const (
	maxSuggest      = 5
	maxSuggestBytes = 4 << 10
)

// Commands returns the shell commands in the last message of agent's
// end-of-turn payload (nil for other events and agents).
func Commands(agent string, payload []byte) []string {
	var msg string
	switch agent {
	case AgentClaude:
		var p claudePayload
		if json.Unmarshal(payload, &p) != nil || p.HookEventName != "Stop" {
			return nil
		}
		msg = p.LastAssistantMessage
	case AgentCodex:
		var p codexPayload
		if json.Unmarshal(payload, &p) != nil || p.Type != "agent-turn-complete" {
			return nil
		}
		msg = p.LastAssistantMessage
	default:
		return nil
	}
	return ShellBlocks(msg)
}

// shellLangs are the fence tags taken as shell; console blocks are a
// transcript ("$ cmd" lines, the rest is output).
var shellLangs = map[string]bool{"bash": true, "sh": true, "zsh": true, "shell": true, "console": true, "terminal": true, "shell-session": true}

// ShellBlocks returns the shell commands in markdown's fenced code blocks:
// blocks tagged as a shell, and untagged ones whose every line looks like
// a command (not YAML, JSON or source code). At most maxSuggest blocks of
// maxSuggestBytes, without duplicates.
func ShellBlocks(md string) []string {
	var out []string
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines) && len(out) < maxSuggest; i++ {
		fence, lang, ok := openFence(lines[i])
		if !ok {
			continue
		}
		var body []string
		j := i + 1
		for ; j < len(lines); j++ {
			if closesFence(lines[j], fence) {
				break
			}
			body = append(body, lines[j])
		}
		i = j
		if cmd := blockCommand(lang, body); cmd != "" && len(cmd) <= maxSuggestBytes && !contains(out, cmd) {
			out = append(out, cmd)
		}
	}
	return out
}

// openFence recognizes a fence opening (``` or ~~~, up to 3 spaces in)
// and its info string's first word, lowercased.
func openFence(line string) (fence, lang string, ok bool) {
	t := strings.TrimLeft(line, " ")
	if len(line)-len(t) > 3 {
		return "", "", false
	}
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(t, f) {
			n := len(t) - len(strings.TrimLeft(t, f[:1]))
			info := strings.TrimSpace(t[n:])
			if f == "```" && strings.Contains(info, "`") {
				return "", "", false
			}
			lang, _, _ = strings.Cut(info, " ")
			return t[:n], strings.ToLower(strings.Trim(lang, "{}.")), true
		}
	}
	return "", "", false
}

func closesFence(line, fence string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == ""
}

// blockCommand is a block's command text ("" when it isn't one).
func blockCommand(lang string, body []string) string {
	var keep []string
	switch {
	case !shellLangs[lang] && lang != "":
		return ""
	case lang == "console" || lang == "shell-session" || lang == "terminal" || hasPrompt(body):
		// A transcript: the prompt lines are the commands, the rest output.
		for _, l := range body {
			if c, ok := cutPrompt(l); ok {
				keep = append(keep, c)
			}
		}
	case shellLangs[lang]:
		keep = body
	default: // untagged: only if every line reads as a command
		for _, l := range body {
			if strings.TrimSpace(l) != "" && !looksLikeCommand(l) {
				return ""
			}
		}
		keep = body
	}
	// No blank lines at either end; the inner ones stay.
	for len(keep) > 0 && strings.TrimSpace(keep[0]) == "" {
		keep = keep[1:]
	}
	for len(keep) > 0 && strings.TrimSpace(keep[len(keep)-1]) == "" {
		keep = keep[:len(keep)-1]
	}
	for i, l := range keep {
		keep[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(keep, "\n")
}

// cutPrompt strips a shell prompt ("$ ", "% ") from a transcript line.
func cutPrompt(l string) (string, bool) {
	t := strings.TrimLeft(l, " ")
	for _, p := range []string{"$ ", "% "} {
		if c, ok := strings.CutPrefix(t, p); ok {
			return c, true
		}
	}
	return "", false
}

// hasPrompt: the block's first line starts with a prompt (a transcript,
// whatever its tag). A prompt-like line further down (inside a
// multi-line string, say) doesn't make one.
func hasPrompt(body []string) bool {
	for _, l := range body {
		if strings.TrimSpace(l) == "" {
			continue
		}
		_, ok := cutPrompt(l)
		return ok
	}
	return false
}

// outputWords start lines of command output, not commands (go test's
// "ok"/"PASS", log levels…).
var outputWords = map[string]bool{"ok": true, "fail": true, "error": true, "warning": true, "warn": true,
	"debug": true, "done": true, "note": true, "total": true}

var (
	// yamlKey: "key: value" or "key:" (and "- item" lists).
	yamlKey = regexp.MustCompile(`^\s*(- |[A-Za-z_][\w.-]*:(\s|$))`)
	// codeStart: lines that open source code rather than a command.
	codeStart = regexp.MustCompile(`^\s*(func|package|import|from|const|let|var|def|class|return|if|for|while|type|interface|export|#include|public|private|fn|use)\b`)
	// cmdStart: a command word: a lowercase name, a path (./x, ~/x, /x)
	// or an assignment (FOO=1 cmd); or a comment. Capitalized or numeric
	// first words are prose or output ("All 12 tests passed", "PASS",
	// "3 files changed").
	cmdStart = regexp.MustCompile(`^\s*(#|[A-Za-z_][\w-]*=\S*\s|(\.{1,2}/|~/|/)?[a-z_][\w.+/-]*(\s|$))`)
)

// looksLikeCommand reports whether an untagged block's line reads as a
// shell command.
func looksLikeCommand(l string) bool {
	t := strings.TrimSpace(l)
	switch {
	case strings.HasPrefix(t, "{"), strings.HasPrefix(t, "}"), strings.HasPrefix(t, "["), strings.HasPrefix(t, "<"),
		strings.HasPrefix(t, "//"), strings.HasSuffix(t, "{"), strings.HasSuffix(t, ";") && !strings.Contains(t, " "),
		yamlKey.MatchString(l), codeStart.MatchString(l):
		return false
	}
	if strings.HasPrefix(t, "#") {
		return true
	}
	first, rest, _ := strings.Cut(t, " ")
	if outputWords[strings.ToLower(strings.TrimRight(first, ":"))] {
		return false
	}
	// A bare file name or relative path with no arguments is a file list
	// ("internal/hooks/commands.go"), not a command; ./x and scripts
	// (.sh) still are.
	if strings.TrimSpace(rest) == "" && strings.ContainsAny(first, "./") &&
		!strings.HasPrefix(first, "./") && !strings.HasPrefix(first, "../") && !strings.HasPrefix(first, "~/") &&
		!strings.HasSuffix(first, ".sh") {
		return false
	}
	return cmdStart.MatchString(l)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
