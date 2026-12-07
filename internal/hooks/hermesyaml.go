package hooks

import (
	"bytes"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Hermes' config.yaml is long and commented by hand. Encoding it back
// whole would drop its blank lines and move comments around, so panal
// only rewrites what it changes: the `hooks:` block, and the list in
// terminal.client_env_passthrough (when it is a one-line [..] list).
// Anything else (a new file, a layout these splices do not handle) is
// encoded whole.

// lineEdit replaces lines [start, end) (0-based) with text.
type lineEdit struct {
	start, end int
	text       string
}

// spliceHermesConfig is old with the changes from its parse to edited,
// written over only the lines they touch; ok false when it cannot.
func spliceHermesConfig(old []byte, edited *yaml.Node) ([]byte, bool) {
	if len(bytes.TrimSpace(old)) == 0 {
		return nil, false
	}
	orig, err := parseHermesConfig(old)
	if err != nil {
		return nil, false
	}
	oroot, nroot := orig.Content[0], edited.Content[0]
	lines := strings.SplitAfter(string(old), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	var edits []lineEdit
	appendText := func(text string) {
		edits = append(edits, lineEdit{start: len(lines), end: len(lines), text: text})
	}

	// hooks:
	oh, nh := mapValue(oroot, "hooks"), mapValue(nroot, "hooks")
	switch {
	case oh == nil && nh != nil:
		appendText(renderKey("hooks", nil, nh))
	case oh != nil && !sameNode(oh, nh):
		start, end, ok := topBlock(oroot, "hooks", lines)
		if !ok {
			return nil, false
		}
		text := ""
		if nh != nil {
			text = renderKey("hooks", keyNode(oroot, "hooks"), nh)
		}
		edits = append(edits, lineEdit{start, end, text})
	}

	// terminal.client_env_passthrough
	ot, nt := mapValue(oroot, "terminal"), mapValue(nroot, "terminal")
	ol, nl := mapValue(ot, "client_env_passthrough"), mapValue(nt, "client_env_passthrough")
	switch {
	case sameNode(ol, nl) && (ot == nil) == (nt == nil):
	case ot != nil && nt == nil:
		start, end, ok := topBlock(oroot, "terminal", lines)
		if !ok {
			return nil, false
		}
		edits = append(edits, lineEdit{start, end, ""})
	case ot == nil && nt != nil:
		if len(nt.Content) != 2 {
			return nil, false
		}
		appendText("terminal:\n  client_env_passthrough: " + flowList(nl) + "\n")
	case ot.Kind != yaml.MappingNode || len(ot.Content) == 0 || ot.Style&yaml.FlowStyle != 0:
		return nil, false
	case ol == nil:
		// A new key, before the first one of terminal:.
		first := ot.Content[0]
		at := first.Line - 1
		if at < 0 || at >= len(lines) || first.Column < 1 {
			return nil, false
		}
		indent := strings.Repeat(" ", first.Column-1)
		edits = append(edits, lineEdit{at, at, indent + "client_env_passthrough: " + flowList(nl) + "\n"})
	default:
		// The one-line [..] list: replaced in its line.
		at := ol.Line - 1
		if ol.Kind != yaml.SequenceNode || ol.Style&yaml.FlowStyle == 0 || at < 0 || at >= len(lines) {
			return nil, false
		}
		line := lines[at]
		open := ol.Column - 1
		if open < 0 || open >= len(line) || line[open] != '[' {
			return nil, false
		}
		end := strings.IndexByte(line[open:], ']')
		if end < 0 || strings.ContainsAny(line[open+1:open+end], "[\"'#") {
			return nil, false
		}
		edits = append(edits, lineEdit{at, at + 1, line[:open] + flowList(nl) + line[open+end+1:]})
	}

	if len(edits) == 0 {
		return old, true
	}
	slices.SortStableFunc(edits, func(a, b lineEdit) int { return b.start - a.start })
	for i := 1; i < len(edits); i++ {
		if edits[i].end > edits[i-1].start {
			return nil, false // overlapping
		}
	}
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	for _, e := range edits {
		lines = slices.Replace(lines, e.start, e.end, e.text)
	}
	return []byte(strings.Join(lines, "")), true
}

// topBlock is the lines of root's key: from its line to the next key's,
// less the blank lines and top-level comments before that one (they
// belong to it).
func topBlock(root *yaml.Node, key string, lines []string) (start, end int, ok bool) {
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value != key {
			continue
		}
		start = root.Content[i].Line - 1
		end = len(lines)
		if i+2 < len(root.Content) {
			end = root.Content[i+2].Line - 1
		}
		if start < 0 || end > len(lines) || start >= end {
			return 0, 0, false
		}
		for end-1 > start {
			l := strings.TrimRight(lines[end-1], "\r\n")
			if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "#") {
				break
			}
			end--
		}
		return start, end, true
	}
	return 0, 0, false
}

func keyNode(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i]
		}
	}
	return nil
}

// renderKey encodes `key: value` at the top level, keeping the original
// key's line comment (its head comment stays in place, above the block).
func renderKey(key string, orig, value *yaml.Node) string {
	k := &yaml.Node{Kind: yaml.ScalarNode, Value: key}
	if orig != nil {
		k.LineComment = orig.LineComment
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{k, value}}); err != nil {
		return ""
	}
	_ = enc.Close()
	return buf.String()
}

// flowList is l as a one-line YAML list ([] for none).
func flowList(l *yaml.Node) string {
	var names []string
	for _, n := range seqItems(l) {
		b, err := yaml.Marshal(n.Value)
		if err != nil {
			return "[]"
		}
		names = append(names, strings.TrimSpace(string(b)))
	}
	return "[" + strings.Join(names, ", ") + "]"
}

// sameNode reports whether a and b hold the same data (comments and
// styles aside).
func sameNode(a, b *yaml.Node) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.Value != b.Value || len(a.Content) != len(b.Content) {
		return false
	}
	if a.Kind == yaml.ScalarNode && a.ShortTag() != b.ShortTag() {
		return false
	}
	for i := range a.Content {
		if !sameNode(a.Content[i], b.Content[i]) {
			return false
		}
	}
	return true
}
