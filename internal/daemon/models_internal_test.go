package daemon

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/elionaz/panal/internal/profile"
)

func TestModelLaunch(t *testing.T) {
	claude := profile.Profile{ID: "claude", ModelFlag: "--model", TakesModel: true}
	opencode := profile.Profile{ID: "opencode", SetupHooks: "opencode", TakesModel: true}
	if a, err := modelLaunch(claude, "opus"); err != nil || !slices.Equal(a, []string{"--model", "opus"}) {
		t.Fatalf("claude %q %v", a, err)
	}
	if a, err := modelLaunch(claude, ""); err != nil || a != nil {
		t.Fatalf("default %q %v", a, err)
	}
	if a, err := modelLaunch(opencode, "anthropic/x"); err != nil || a != nil {
		t.Fatalf("opencode %q %v", a, err)
	}
	if _, err := modelLaunch(profile.Profile{ID: "amp"}, "x"); err == nil {
		t.Fatal("a profile without a model flag took a model")
	}
}

// opencode's model goes in its inline config, merged over the one
// panal (or the user) already sets.
func TestOpencodeModelEnv(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG_CONTENT", "")
	oc := profile.Profile{ID: "opencode", SetupHooks: "opencode", TakesModel: true}
	env := []string{"A=1", `OPENCODE_CONFIG_CONTENT={"plugins":[{"package":"/h/p"}]}`}
	kv, err := opencodeModelEnv(oc, env, "anthropic/claude-x")
	if err != nil {
		t.Fatal(err)
	}
	v, ok := strings.CutPrefix(kv, "OPENCODE_CONFIG_CONTENT=")
	var cfg map[string]any
	if !ok || json.Unmarshal([]byte(v), &cfg) != nil || cfg["model"] != "anthropic/claude-x" || cfg["plugins"] == nil {
		t.Fatalf("env %q", kv)
	}
	if kv, err := opencodeModelEnv(oc, nil, "m1"); err != nil || kv != `OPENCODE_CONFIG_CONTENT={"model":"m1"}` {
		t.Fatalf("alone %q %v", kv, err)
	}
	if kv, _ := opencodeModelEnv(oc, env, ""); kv != "" {
		t.Fatalf("no model %q", kv)
	}
	if kv, _ := opencodeModelEnv(profile.Profile{ID: "claude", ModelFlag: "--model"}, env, "x"); kv != "" {
		t.Fatalf("flag agent %q", kv)
	}
	if _, err := opencodeModelEnv(oc, []string{"OPENCODE_CONFIG_CONTENT=not json"}, "x"); err == nil {
		t.Fatal("bad config accepted")
	}
}
