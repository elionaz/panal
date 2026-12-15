package profile

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func modelIDs(ms []Model) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// `opencode models` (v2.1.4): provider/model, one per line.
func TestParseModelLinesOpencode(t *testing.T) {
	ms := ParseModelLines(readFixture(t, "opencode-models.txt"))
	if len(ms) != 19 {
		t.Fatalf("got %d models: %v", len(ms), modelIDs(ms))
	}
	if ms[0] != (Model{ID: "anthropic/claude-fable-5", Group: "anthropic"}) {
		t.Fatalf("first = %+v", ms[0])
	}
	last := ms[len(ms)-1]
	if last.ID != "openrouter/~z-ai/glm-flash-latest:tee" || last.Group != "openrouter" {
		t.Fatalf("last = %+v", last)
	}
	groups := map[string]bool{}
	for _, m := range ms {
		groups[m.Group] = true
	}
	if len(groups) != 4 {
		t.Fatalf("groups %v", groups)
	}
}

// `cursor-agent models`: a header, "id - Name" lines (some with
// zero-width spaces after the name) and a tip.
func TestParseModelLinesCursor(t *testing.T) {
	ms := ParseModelLines(readFixture(t, "cursor-models.txt"))
	if len(ms) != 12 {
		t.Fatalf("got %d models: %v", len(ms), modelIDs(ms))
	}
	if ms[0] != (Model{ID: "auto", Name: "Auto (default)"}) {
		t.Fatalf("first = %+v", ms[0])
	}
	for _, m := range ms {
		if m.Group != "" || strings.ContainsFunc(m.Name, func(r rune) bool { return r == '\u200b' }) {
			t.Fatalf("model %+v", m)
		}
	}
	if i := slices.IndexFunc(ms, func(m Model) bool { return m.ID == "grok-4.7-low-fast" }); i < 0 || ms[i].Name != "Grok 4.7 Low Fast" {
		t.Fatalf("zero-width name not cleaned: %v", ms)
	}
}

func TestParseModelLinesSkipsJunk(t *testing.T) {
	out := "\x1b[1mModels\x1b[0m:\n\n\x1b[32msonnet\x1b[0m\n-bad\nsonnet\nwith space - X\n  haiku - Haiku  \n"
	if got := modelIDs(ParseModelLines([]byte(out))); !slices.Equal(got, []string{"Models:", "sonnet", "haiku"}) {
		t.Fatalf("got %v", got)
	}
}

// codex's models_cache.json (slugs and names only): hidden models are
// left out, the rest follow codex's priority.
func TestParseCodexModels(t *testing.T) {
	ms, err := ParseCodexModels(readFixture(t, "codex-models_cache.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := modelIDs(ms); !slices.Equal(got, []string{"gpt-6-luna", "gpt-5.6-luna"}) {
		t.Fatalf("got %v", got)
	}
	if ms[0].Name != "GPT-6-Luna" {
		t.Fatalf("name %+v", ms[0])
	}
	if _, err := ParseCodexModels([]byte("{")); err == nil {
		t.Fatal("bad json accepted")
	}
}

func TestExpandModelsFile(t *testing.T) {
	home, _ := os.UserHomeDir()
	env := map[string]string{"CODEX_HOME": "/x/codex"}
	get := func(k string) string { return env[k] }
	if got := ExpandModelsFile("${CODEX_HOME:-~/.codex}/models_cache.json", get); got != "/x/codex/models_cache.json" {
		t.Fatal(got)
	}
	delete(env, "CODEX_HOME")
	if got := ExpandModelsFile("${CODEX_HOME:-~/.codex}/models_cache.json", get); got != filepath.Join(home, ".codex/models_cache.json") {
		t.Fatal(got)
	}
	if got := ExpandModelsFile("~/m.json", get); got != filepath.Join(home, "m.json") {
		t.Fatal(got)
	}
}

func TestCheckModel(t *testing.T) {
	for in, want := range map[string]string{"": "", "  ": "", " opus ": "opus", "anthropic/claude-x": "anthropic/claude-x",
		"claude-opus-4-8[context=1m,effort=high]": "claude-opus-4-8[context=1m,effort=high]"} {
		if got, err := CheckModel(in); err != nil || got != want {
			t.Errorf("CheckModel(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"-x", "--dangerously-skip-permissions", "a b", "a\tb", "a\nb", "a\x00b", strings.Repeat("m", MaxModel+1)} {
		if _, err := CheckModel(bad); err == nil {
			t.Errorf("CheckModel(%q) accepted", bad)
		}
	}
}

// model_flag and models_cmd come from the catalog, are overridden from
// profiles.yaml and inherited by variants.
func TestModelFields(t *testing.T) {
	_, look := fakePath(t, "claude", "opencode", "codex", "mycli")
	es, err := Parse([]byte(`
- id: fast
  extends: claude
- id: opencode
  model_flag: none
- id: mine
  cmd: mycli
  model_flag: --llm
  models_cmd: [list-models]
- id: bad
  cmd: mycli
  model_flag: llm
- id: codex
  models_cmd: [models, --plain]
`))
	if err != nil {
		t.Fatal(err)
	}
	ps := Resolve(es, look)
	cl := mustFind(t, ps, "claude")
	if cl.ModelFlag != "--model" || !cl.TakesModel || !slices.Equal(cl.ModelAliases, []string{"fable", "opus", "sonnet", "haiku"}) {
		t.Fatalf("claude = %+v", cl)
	}
	if f := mustFind(t, ps, "fast"); f.ModelFlag != "--model" || !f.TakesModel || len(f.ModelAliases) != 4 {
		t.Fatalf("variant = %+v", f)
	}
	if oc := mustFind(t, ps, "opencode"); oc.TakesModel || oc.ModelFlag != "" || !slices.Equal(oc.ModelsCmd, []string{"models"}) {
		t.Fatalf("opencode = %+v", oc)
	}
	if oc := mustFind(t, Resolve(nil, look), "opencode"); !oc.TakesModel || oc.ModelFlag != "" {
		t.Fatalf("catalog opencode = %+v", oc)
	}
	if m := mustFind(t, ps, "mine"); m.ModelFlag != "--llm" || !m.TakesModel || !slices.Equal(m.ModelsCmd, []string{"list-models"}) {
		t.Fatalf("mine = %+v", m)
	}
	if b := mustFind(t, ps, "bad"); !strings.Contains(b.Error, "model_flag") {
		t.Fatalf("bad = %+v", b)
	}
	if cx := mustFind(t, ps, "codex"); cx.ModelsFile != "" || !slices.Equal(cx.ModelsCmd, []string{"models", "--plain"}) || cx.ModelFlag != "-m" {
		t.Fatalf("codex = %+v", cx)
	}
	if sh := mustFind(t, ps, "shell"); sh.TakesModel {
		t.Fatalf("shell = %+v", sh)
	}
}
