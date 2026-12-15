package profile

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Model is one model an agent offers. Group is its provider when the id
// names one (anthropic/claude-…); Name its display name when the agent
// gives one.
type Model struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Group string `json:"group,omitempty"`
}

// MaxModels bounds a list (opencode alone lists hundreds).
const MaxModels = 5000

// ansiRe matches terminal escape sequences (colors).
var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

// ParseModelLines reads a models command's output: one model per line,
// "id" or "id - Display Name". Lines whose id is not a valid model
// (headers, tips) are skipped, and so are repeated ids. Colors and
// invisible formatting characters (zero-width spaces) are removed.
func ParseModelLines(out []byte) []Model {
	var ms []Model
	seen := map[string]bool{}
	for line := range strings.Lines(ansiRe.ReplaceAllString(string(out), "")) {
		line = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Cf, r) {
				return -1
			}
			return r
		}, line))
		id, name, _ := strings.Cut(line, " - ")
		id, name = strings.TrimSpace(id), strings.TrimSpace(name)
		if m, err := CheckModel(id); err != nil || m == "" || seen[id] {
			continue
		}
		seen[id] = true
		group := ""
		if g, _, ok := strings.Cut(id, "/"); ok {
			group = g
		}
		ms = append(ms, Model{ID: id, Name: name, Group: group})
		if len(ms) == MaxModels {
			break
		}
	}
	return ms
}

// ParseCodexModels reads codex's models cache (models_cache.json): the
// models it lists, by its priority; hidden ones are left out.
func ParseCodexModels(data []byte) ([]Model, error) {
	type entry struct {
		Slug        string `json:"slug"`
		DisplayName string `json:"display_name"`
		Visibility  string `json:"visibility"`
		Priority    int    `json:"priority"`
	}
	var f struct {
		Models []entry `json:"models"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("codex models cache: %w", err)
	}
	slices.SortStableFunc(f.Models, func(a, b entry) int { return cmp.Compare(a.Priority, b.Priority) })
	ms := []Model{}
	for _, m := range f.Models {
		if id, err := CheckModel(m.Slug); err != nil || id == "" || m.Visibility == "hide" {
			continue
		}
		ms = append(ms, Model{ID: m.Slug, Name: m.DisplayName})
	}
	return ms, nil
}

// AliasModels is a fixed list of aliases as models.
func AliasModels(aliases []string) []Model {
	ms := make([]Model, 0, len(aliases))
	for _, a := range aliases {
		ms = append(ms, Model{ID: a})
	}
	return ms
}

// ExpandModelsFile expands $VARS (looked up with getenv), ${VAR:-default}
// and a leading ~ in a ModelsFile path.
func ExpandModelsFile(path string, getenv func(string) string) string {
	home, _ := os.UserHomeDir()
	tilde := func(p string) string {
		if p == "~" || strings.HasPrefix(p, "~/") {
			return filepath.Join(home, p[1:])
		}
		return p
	}
	return tilde(os.Expand(path, func(name string) string {
		name, def, hasDef := strings.Cut(name, ":-")
		if v := getenv(name); v != "" || !hasDef {
			return v
		}
		return tilde(def)
	}))
}
