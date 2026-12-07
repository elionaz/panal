package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/status"
)

// Hermes Agent (https://hermes-agent.nousresearch.com/) runs shell hooks
// declared under `hooks:` in $HERMES_HOME/config.yaml, piping each a JSON
// payload on stdin:
//
//	{"hook_event_name":"pre_tool_call","tool_name":"terminal",
//	 "tool_input":{"command":"go test ./..."},"session_id":"…","cwd":"…",
//	 "profile":"default","extra":{…event-specific…}}
//
// Hooks are only read from that file (no per-launch flag or variable), so
// unlike the other agents the integration is not set up at launch: the
// user connects it once (ConnectHermes, from Settings or `panal hermes
// connect`), which adds panal's entries to the file. The command carries
// no --sock: it reaches the daemon of the session it runs in through the
// PANAL_SESSION / PANAL_HOME / PANAL_SOCK the daemon puts in every
// session's environment, and does nothing outside panal (no
// PANAL_SESSION). Hermes asks to approve each (event, command) the first
// time it sees it.

// hermesEvents are the hooks panal adds; see parseHermes.
var hermesEvents = []string{"pre_llm_call", "pre_tool_call", "post_api_request",
	"on_human_input_request", "on_human_input_resolved", "on_session_end"}

// hermesHookTimeout is each hook's timeout (seconds).
const hermesHookTimeout = 5

// hermesCommandSuffix ends every command panal adds, whatever the
// executable's path: how its entries are told from the user's.
const hermesCommandSuffix = " notify --from-hook " + AgentHermes

// HermesHookCommand is the command panal's Hermes hooks run (Hermes splits
// it like a POSIX shell, without running one).
func HermesHookCommand(exe string) string {
	return shellQuote(exe) + hermesCommandSuffix
}

func isPanalHermesCommand(cmd string) bool {
	return strings.HasSuffix(strings.TrimSpace(cmd), hermesCommandSuffix)
}

// HermesConfigPath is the config.yaml Hermes reads: $HERMES_HOME's, else
// ~/.hermes's ("" without a home).
func HermesConfigPath() string {
	if d := os.Getenv("HERMES_HOME"); d != "" {
		return filepath.Join(d, "config.yaml")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".hermes", "config.yaml")
}

// HermesState is whether panal's hooks are in Hermes' config: Connected
// when any is, Current when all of them are there and run exe.
type HermesState struct {
	Connected bool
	Current   bool
}

// HermesStatus reads path (a missing file: not connected).
func HermesStatus(path, exe string) (HermesState, error) {
	doc, err := readHermesConfig(path)
	if err != nil {
		return HermesState{}, err
	}
	hooks := mapValue(doc, "hooks")
	if hooks == nil || hooks.Kind != yaml.MappingNode {
		return HermesState{}, nil
	}
	want := HermesHookCommand(exe)
	var st HermesState
	current := 0
	for i := 0; i+1 < len(hooks.Content); i += 2 {
		ev, list := hooks.Content[i].Value, hooks.Content[i+1]
		for _, e := range seqItems(list) {
			cmd := scalarOf(e, "command")
			if !isPanalHermesCommand(cmd) {
				continue
			}
			st.Connected = true
			if cmd == want && containsStr(hermesEvents, ev) {
				current++
			}
		}
	}
	st.Current = current == len(hermesEvents) && hasHermesPassthrough(doc)
	return st, nil
}

// hermesPassthrough are the variables of a panal session Hermes passes
// from its terminal (the client) to the tools it runs in its gateway
// (terminal.client_env_passthrough), so `panal msg send` from a Hermes
// tool comes from its session (protocol.EnvProof).
var hermesPassthrough = []string{"PANAL_SESSION", "PANAL_SESSION_PROOF", "PANAL_SOCK", "PANAL_HOME"}

func hasHermesPassthrough(root *yaml.Node) bool {
	list := seqItems(mapValue(mapValue(root, "terminal"), "client_env_passthrough"))
	for _, name := range hermesPassthrough {
		found := false
		for _, n := range list {
			found = found || (n.Kind == yaml.ScalarNode && n.Value == name)
		}
		if !found {
			return false
		}
	}
	return true
}

// addHermesPassthrough adds the missing hermesPassthrough names to
// terminal.client_env_passthrough.
func addHermesPassthrough(path string, root *yaml.Node) error {
	terminal := mapValue(root, "terminal")
	switch {
	case terminal == nil:
		terminal = &yaml.Node{Kind: yaml.MappingNode}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "terminal"}, terminal)
	case terminal.Kind == yaml.ScalarNode && (terminal.Tag == "!!null" || terminal.Value == ""):
		*terminal = yaml.Node{Kind: yaml.MappingNode}
	case terminal.Kind != yaml.MappingNode:
		return fmt.Errorf("%s: terminal: is not a mapping", path)
	}
	list := mapValue(terminal, "client_env_passthrough")
	switch {
	case list == nil:
		list = &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		terminal.Content = append(terminal.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "client_env_passthrough"}, list)
	case list.Kind == yaml.ScalarNode && (list.Tag == "!!null" || list.Value == ""):
		*list = yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle, LineComment: list.LineComment}
	case list.Kind != yaml.SequenceNode:
		return fmt.Errorf("%s: terminal.client_env_passthrough is not a list", path)
	}
	for _, name := range hermesPassthrough {
		found := false
		for _, n := range list.Content {
			found = found || (n.Kind == yaml.ScalarNode && n.Value == name)
		}
		if !found {
			list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: name})
		}
	}
	return nil
}

// removeHermesPassthrough takes panal's names out of
// terminal.client_env_passthrough. An emptied list stays (empty), unless
// it is all `terminal:` has: then that goes.
func removeHermesPassthrough(root *yaml.Node) {
	terminal := mapValue(root, "terminal")
	list := mapValue(terminal, "client_env_passthrough")
	if list == nil || list.Kind != yaml.SequenceNode {
		return
	}
	defer func() {
		if len(list.Content) == 0 && len(terminal.Content) == 2 {
			deleteKey(root, "terminal")
		}
	}()
	kept := list.Content[:0]
	for _, n := range list.Content {
		if n.Kind == yaml.ScalarNode && containsStr(hermesPassthrough, n.Value) {
			continue
		}
		kept = append(kept, n)
	}
	list.Content = kept
}

// ConnectHermes adds panal's hooks to the Hermes config at path (created
// if missing), replacing any it added before and keeping everything else.
// The first time it changes an existing file it keeps a copy next to it
// (config.yaml.panal-backup).
func ConnectHermes(path, exe string) error {
	return editHermesConfig(path, func(root, hooks *yaml.Node) error {
		if err := addHermesPassthrough(path, root); err != nil {
			return err
		}
		removePanalHermes(hooks)
		cmd := HermesHookCommand(exe)
		for _, ev := range hermesEvents {
			list := mapValue(hooks, ev)
			if list == nil || list.Kind != yaml.SequenceNode {
				if list != nil { // null or empty: replaced
					deleteKey(hooks, ev)
				}
				list = &yaml.Node{Kind: yaml.SequenceNode}
				hooks.Content = append(hooks.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: ev}, list)
			}
			list.Content = append(list.Content, &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
				{Kind: yaml.ScalarNode, Value: "command"}, {Kind: yaml.ScalarNode, Value: cmd, Style: yaml.DoubleQuotedStyle},
				{Kind: yaml.ScalarNode, Value: "timeout"}, {Kind: yaml.ScalarNode, Value: fmt.Sprint(hermesHookTimeout), Tag: "!!int"},
			}})
		}
		return nil
	})
}

// DisconnectHermes removes panal's hooks from the Hermes config at path,
// and the event lists (and `hooks:`) they leave empty.
func DisconnectHermes(path string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return editHermesConfig(path, func(root, hooks *yaml.Node) error {
		removeHermesPassthrough(root)
		removePanalHermes(hooks)
		return nil
	})
}

// removePanalHermes drops panal's entries from every event list, and the
// lists that only had panal's.
func removePanalHermes(hooks *yaml.Node) {
	out := hooks.Content[:0]
	for i := 0; i+1 < len(hooks.Content); i += 2 {
		k, list := hooks.Content[i], hooks.Content[i+1]
		if list.Kind == yaml.SequenceNode {
			kept, dropped := list.Content[:0], false
			for _, e := range list.Content {
				if isPanalHermesCommand(scalarOf(e, "command")) {
					dropped = true
					continue
				}
				kept = append(kept, e)
			}
			list.Content = kept
			if dropped && len(kept) == 0 {
				continue
			}
		}
		out = append(out, k, list)
	}
	hooks.Content = out
}

// editHermesConfig applies edit to the config at path (created when
// missing): its root and its `hooks:` mapping. It writes the file back
// when it changed.
func editHermesConfig(path string, edit func(root, hooks *yaml.Node) error) error {
	if path == "" {
		return errors.New("no Hermes config: no home directory")
	}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	doc, err := parseHermesConfig(old)
	if err != nil {
		return err
	}
	root := doc.Content[0]
	hooks := mapValue(root, "hooks")
	switch {
	case hooks == nil:
		hooks = &yaml.Node{Kind: yaml.MappingNode}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "hooks"}, hooks)
	case hooks.Kind == yaml.ScalarNode && (hooks.Tag == "!!null" || hooks.Value == ""):
		*hooks = yaml.Node{Kind: yaml.MappingNode}
	case hooks.Kind != yaml.MappingNode:
		return fmt.Errorf("%s: hooks: is not a mapping", path)
	}
	if err := edit(root, hooks); err != nil {
		return err
	}
	if len(hooks.Content) == 0 {
		deleteKey(root, "hooks")
	}
	out, spliced := spliceHermesConfig(old, doc)
	if !spliced {
		var buf bytes.Buffer
		enc := yaml.NewEncoder(&buf)
		enc.SetIndent(2)
		if len(root.Content) > 0 {
			if err := enc.Encode(doc); err != nil {
				return err
			}
			if err := enc.Close(); err != nil {
				return err
			}
		}
		out = buf.Bytes()
	}
	if bytes.Equal(out, old) {
		return nil
	}
	if old != nil {
		backup := path + ".panal-backup"
		if _, err := os.Stat(backup); errors.Is(err, fs.ErrNotExist) {
			if err := os.WriteFile(backup, old, 0o600); err != nil {
				return err
			}
		}
	}
	return writeConfigFile(path, out)
}

// writeConfigFile replaces path atomically, keeping its mode (0600 when new).
func writeConfigFile(path string, data []byte) error {
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config.yaml-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func readHermesConfig(path string) (*yaml.Node, error) {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	doc, err := parseHermesConfig(b)
	if err != nil {
		return nil, err
	}
	return doc.Content[0], nil
}

// parseHermesConfig is the document in b, with a mapping at its root (an
// empty one for an empty file).
func parseHermesConfig(b []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, fmt.Errorf("Hermes config.yaml: %w", err)
	}
	if doc.Kind == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("Hermes config.yaml: not a mapping")
	}
	return &doc, nil
}

func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

func deleteKey(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func seqItems(n *yaml.Node) []*yaml.Node {
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	return n.Content
}

func scalarOf(m *yaml.Node, key string) string {
	if v := mapValue(m, key); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// setupHermes checks the integration at launch; it never writes Hermes'
// config (that is ConnectHermes, asked for by the user).
func setupHermes(exe string) (Injection, error) {
	st, err := HermesStatus(HermesConfigPath(), exe)
	switch {
	case err != nil:
		return Injection{Note: "Hermes hooks: " + err.Error()}, nil
	case !st.Connected:
		return Injection{Note: "Hermes hooks off: connect Hermes in Settings → Agents (or panal hermes connect)"}, nil
	case !st.Current:
		return Injection{Note: "Hermes hooks out of date: connect Hermes again in Settings → Agents"}, nil
	}
	return Injection{}, nil
}

// hermesPayload is what Hermes pipes to a shell hook.
type hermesPayload struct {
	Event     string          `json:"hook_event_name"`
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
	SessionID string          `json:"session_id"`
	Extra     struct {
		Model         string  `json:"model"`
		ResponseModel string  `json:"response_model"`
		Kind          string  `json:"kind"`
		Prompt        string  `json:"prompt"`
		Completed     bool    `json:"completed"`
		Failed        bool    `json:"failed"`
		Interrupted   bool    `json:"interrupted"`
		ExitReason    string  `json:"turn_exit_reason"`
		ContextLength float64 `json:"context_length"`
		Usage         struct {
			InputTokens float64 `json:"input_tokens"`
		} `json:"usage"`
	} `json:"extra"`
}

func decodeHermes(data []byte) (hermesPayload, error) {
	var p hermesPayload
	if err := json.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("hermes hook payload: %w", err)
	}
	return p, nil
}

// parseHermes maps Hermes' hook events to states: pre_llm_call starts a
// turn (it runs once per user message), on_session_end ends it (it fires
// after every turn, despite its name), on_human_input_request/_resolved
// bracket a wait for the user (an approval, a clarify question, a sudo
// password).
func parseHermes(data []byte) (status.Event, bool, error) {
	p, err := decodeHermes(data)
	if err != nil {
		return status.Event{}, false, err
	}
	switch p.Event {
	case "pre_llm_call":
		return withActivity(status.Event{State: status.Running, Turn: true}, i18n.ActThinking, ""), true, nil
	case "pre_tool_call":
		kind, target := ToolActivityParts(canonicalTool(AgentHermes, p.ToolName), p.ToolInput)
		return withActivity(status.Event{State: status.Running}, kind, target), true, nil
	case "on_human_input_request":
		kind := status.KindPermission
		if p.Extra.Kind == "clarify" {
			kind = status.KindQuestion
		}
		return status.Event{State: status.WaitingInput, Kind: kind, Message: clip(oneLine(p.Extra.Prompt))}, true, nil
	case "on_human_input_resolved":
		return status.Event{State: status.Running}, true, nil
	case "on_session_end":
		switch {
		case p.Extra.Interrupted:
			return status.Event{State: status.Idle, Kind: status.KindDone, Message: "Interrupted"}, true, nil
		case p.Extra.Failed:
			return status.Event{State: status.Idle, Kind: status.KindError, Message: clip(p.Extra.ExitReason)}, true, nil
		}
		return status.Event{State: status.Idle, Kind: status.KindDone}, true, nil
	}
	return status.Event{}, false, nil
}

// HermesContext is how full the context is (0-100) after an API call
// (post_api_request: the input tokens of the call over the model's
// context length); ok false for any other event.
func HermesContext(data []byte) (float64, bool) {
	p, err := decodeHermes(data)
	if err != nil || p.Event != "post_api_request" || p.Extra.ContextLength <= 0 || p.Extra.Usage.InputTokens <= 0 {
		return 0, false
	}
	return min(p.Extra.Usage.InputTokens/p.Extra.ContextLength*100, 100), true
}
