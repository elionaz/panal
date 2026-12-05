package hooks

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The generated plugin, run by node with a fake event stream: what each
// step costs adds up per session (subagents' to their parent's), a step
// seen twice counts once, and steps without a cost send nothing.
func TestOpencodePluginCost(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	got := filepath.Join(dir, "got.jsonl")
	notify := filepath.Join(dir, "notify.sh")
	if err := os.WriteFile(notify, []byte("#!/bin/sh\ncat >> \""+got+"\"\necho >> \""+got+"\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	// The fake notify is the plugin's command; it ignores its arguments.
	if err := os.WriteFile(filepath.Join(dir, "plugin.mjs"), OpencodePlugin(notify, "/s.sock"), 0o600); err != nil {
		t.Fatal(err)
	}
	events := []map[string]any{
		{"type": "session.created", "data": map[string]any{"sessionID": "main"}},
		{"type": "session.created", "data": map[string]any{"sessionID": "sub", "parentID": "main"}},
		{"type": "session.step.ended", "data": map[string]any{"sessionID": "main", "assistantMessageID": "m1", "cost": 0.5}},
		{"type": "session.step.ended", "data": map[string]any{"sessionID": "main", "assistantMessageID": "m1", "cost": 0.5}}, // again
		{"type": "session.step.ended", "data": map[string]any{"sessionID": "sub", "assistantMessageID": "s1", "cost": 0.25}},
		{"type": "session.step.ended", "data": map[string]any{"sessionID": "main", "assistantMessageID": "m2", "cost": 0}}, // free
		{"type": "session.step.failed", "data": map[string]any{"sessionID": "main", "assistantMessageID": "m3"}},           // no cost
		{"type": "session.step.failed", "data": map[string]any{"sessionID": "main", "assistantMessageID": "m4", "cost": 0.125}},
	}
	evs, _ := json.Marshal(events)
	driver := `import plugin from "./plugin.mjs"
const events = ` + string(evs) + `
plugin.setup({ event: { subscribe: async function* () { for (const e of events) yield e } } })
setTimeout(() => {}, 1500)
`
	if err := os.WriteFile(filepath.Join(dir, "driver.mjs"), []byte(driver), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "driver.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PANAL_SESSION=s1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	var costs []float64
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		b, _ := os.ReadFile(got)
		costs = costs[:0]
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var p struct {
				Event     string   `json:"event"`
				SessionID string   `json:"sessionID"`
				CostUSD   *float64 `json:"costUsd"`
			}
			if json.Unmarshal([]byte(l), &p) != nil || p.Event != "usage" {
				continue
			}
			if p.SessionID != "main" || p.CostUSD == nil {
				t.Fatalf("usage line %s", l)
			}
			costs = append(costs, *p.CostUSD)
		}
		if len(costs) >= 3 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(costs) != 3 || costs[0] != 0.5 || costs[1] != 0.75 || costs[2] != 0.875 {
		t.Fatalf("costs sent %v", costs)
	}
}
