package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/settings"
)

func ptr(s string) *string { return &s }

func TestUpdate(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := r.Add(t.TempDir(), "api")
	b, _ := r.Add(t.TempDir(), "web")

	got, err := r.Update(a.ID, Patch{Name: ptr("  backend "), Color: ptr("teal"), Icon: ptr(" 🚀 ")})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "backend" || got.Color != "teal" || got.Icon != "🚀" || got.Path != a.Path || got.AddedAt != a.AddedAt {
		t.Fatalf("update: %+v", got)
	}
	// nil fields stay; empty ones go back to automatic.
	if got, err = r.Update(a.ID, Patch{Icon: ptr("")}); err != nil || got.Icon != "" || got.Color != "teal" || got.Name != "backend" {
		t.Fatalf("clear icon: %+v %v", got, err)
	}
	// ZWJ sequences and flags fit.
	for _, icon := range []string{"👩‍💻", "🇨🇱", "❤️", "👨‍👩‍👧‍👦", "🏴󠁧󠁢󠁳󠁣󠁴󠁿", "👩🏽‍❤️‍💋‍👨🏻", "AB"} {
		if _, err := r.Update(a.ID, Patch{Icon: ptr(icon)}); err != nil {
			t.Errorf("icon %q: %v", icon, err)
		}
	}

	// Persisted.
	r2, _ := Open(file)
	if p, _ := r2.Get(a.ID); p.Name != "backend" || p.Color != "teal" || p.Icon != "AB" {
		t.Fatalf("reload: %+v", p)
	}

	cases := []struct {
		patch Patch
		code  string
	}{
		{Patch{Name: ptr("   ")}, apierr.ProjectNameEmpty},
		{Patch{Name: ptr("web")}, apierr.ProjectNameTaken},
		{Patch{Name: ptr(b.ID)}, apierr.ProjectNameTaken},
		{Patch{Name: ptr("a\nb")}, apierr.ProjectNameInvalid},
		{Patch{Name: ptr(strings.Repeat("n", 81))}, apierr.ProjectNameInvalid},
		{Patch{Color: ptr("chartreuse")}, apierr.ProjectColorInvalid},
		{Patch{Icon: ptr(strings.Repeat("x", 17))}, apierr.ProjectIconInvalid},
		{Patch{Icon: ptr("a\x07")}, apierr.ProjectIconInvalid},
	}
	for _, c := range cases {
		before, _ := r.Get(a.ID)
		_, err := r.Update(a.ID, c.patch)
		if err == nil {
			t.Errorf("%+v: want an error", c.patch)
			continue
		}
		if code, _, _ := apierr.Code(err); code != c.code {
			t.Errorf("%+v: code %q, want %q", c.patch, code, c.code)
		}
		if after, _ := r.Get(a.ID); after != before {
			t.Errorf("%+v: a refused patch changed the project: %+v", c.patch, after)
		}
	}
	// Keeping its own name is not "taken".
	if _, err := r.Update(b.ID, Patch{Name: ptr("web")}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Update("nope", Patch{}); err == nil {
		t.Fatal("unknown id: want an error")
	}
}

// A save that fails leaves the registry as it was.
func TestUpdateRollback(t *testing.T) {
	dir := t.TempDir()
	r, _ := Open(filepath.Join(dir, "cfg", "projects.json"))
	a, _ := r.Add(t.TempDir(), "api")
	os.RemoveAll(filepath.Join(dir, "cfg"))
	os.WriteFile(filepath.Join(dir, "cfg"), nil, 0o600) // a file where the folder was
	if _, err := r.Update(a.ID, Patch{Name: ptr("other")}); err == nil {
		t.Fatal("want a save error")
	}
	if p, _ := r.Get(a.ID); p.Name != "api" {
		t.Fatalf("not rolled back: %+v", p)
	}
}

// Files written before badges existed load with an automatic badge, and an
// automatic badge is not written out.
func TestBadgeFieldsOptional(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	os.WriteFile(file, []byte(`{"version":1,"projects":[{"id":"ab12","name":"api","path":"/x","addedAt":"2026-01-02T03:04:05Z"}]}`), 0o600)
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := r.Get("ab12"); p.Color != "" || p.Icon != "" {
		t.Fatalf("old file: %+v", p)
	}
	if _, err := r.Update("ab12", Patch{Name: ptr("api2")}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	if strings.Contains(string(data), "color") || strings.Contains(string(data), "icon") {
		t.Fatalf("empty badge fields written: %s", data)
	}
}

func TestUpdateMessages(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := r.Add(t.TempDir(), "api")
	for in, want := range map[string]string{"manual": MessagesManual, " auto ": MessagesAuto, "default": "", "": ""} {
		got, err := r.Update(a.ID, Patch{Messages: ptr(in)})
		if err != nil || got.Messages != want {
			t.Fatalf("messages %q = %+v, %v", in, got, err)
		}
	}
	if _, err := r.Update(a.ID, Patch{Messages: ptr("loud")}); err == nil {
		t.Fatal("unknown mode accepted")
	}
	r.Update(a.ID, Patch{Messages: ptr("manual")})
	re, _ := Open(file)
	if p, _ := re.Get(a.ID); p.Messages != MessagesManual {
		t.Fatalf("after reload: %+v", p)
	}
	if p, _ := r.Update(a.ID, Patch{Name: ptr("x")}); p.Messages != MessagesManual {
		t.Fatal("a name change reset the mode")
	}
}

func TestUpdateReview(t *testing.T) {
	file := filepath.Join(t.TempDir(), "projects.json")
	r, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := r.Add(t.TempDir(), "api")
	def := settings.Review{Auto: true, Agent: "claude", Rounds: 4, Merge: false, Learnings: LearningsApprove}
	// Nothing of its own: the general settings.
	if got := a.Review.Resolve(def); got != def {
		t.Fatalf("inherited: %+v", got)
	}
	off, on, n := false, true, 5
	got, err := r.Update(a.ID, Patch{ReviewAuto: &off, ReviewAutoMerge: &on, ReviewProfile: ptr(" codex "), ReviewRounds: &n})
	if err != nil {
		t.Fatal(err)
	}
	want := settings.Review{Auto: false, Agent: "codex", Rounds: 5, Merge: true, Learnings: LearningsApprove}
	if res := got.Review.Resolve(def); res != want {
		t.Fatalf("own settings: %+v", res)
	}
	// "session" (the session's own agent) is a setting of its own, not inheriting.
	if got, err = r.Update(a.ID, Patch{ReviewProfile: ptr("")}); err != nil || got.Review.Resolve(def).Agent != "" {
		t.Fatalf("session's agent: %+v, %v", got.Review, err)
	}
	for _, bad := range []int{-1, MaxReviewRounds + 1} {
		if _, err := r.Update(a.ID, Patch{ReviewRounds: &bad}); err == nil {
			t.Errorf("rounds %d accepted", bad)
		}
	}
	if got, err := r.Update(a.ID, Patch{ReviewLearnings: ptr("auto")}); err != nil || got.Review.Resolve(def).Learnings != LearningsAuto {
		t.Fatalf("learnings auto: %+v, %v", got.Review, err)
	}
	if _, err := r.Update(a.ID, Patch{ReviewLearnings: ptr("sometimes")}); err == nil {
		t.Error("unknown learnings mode accepted")
	}
	// Fixing: its own mode and agent ("" set: the PR's own agent).
	got, err = r.Update(a.ID, Patch{ReviewFix: ptr("auto"), ReviewFixProfile: ptr("")})
	if res := got.Review.Resolve(settings.Review{Fix: FixAsk, FixAgent: "codex"}); err != nil || res.Fix != FixAuto || res.FixAgent != "" {
		t.Fatalf("fix: %+v, %v", res, err)
	}
	// Blocking merges: its own, then the general one again.
	if got, err = r.Update(a.ID, Patch{ReviewBlock: new(true)}); err != nil || !got.Review.Resolve(settings.Review{}).Block {
		t.Fatalf("block: %+v, %v", got.Review, err)
	}
	if got, err = r.Update(a.ID, Patch{ReviewReset: []string{ReviewFieldBlock}}); err != nil || got.Review.Block != nil {
		t.Fatalf("block reset: %+v, %v", got.Review, err)
	}
	if _, err := r.Update(a.ID, Patch{ReviewFix: ptr("sometimes")}); err == nil {
		t.Error("unknown fix mode accepted")
	}
	if got, err = r.Update(a.ID, Patch{ReviewReset: []string{ReviewFieldFix, ReviewFieldFixAgent}}); err != nil || got.Review.Fix != "" || got.Review.FixProfileID != nil {
		t.Fatalf("fix reset: %+v, %v", got.Review, err)
	}
	if _, err := r.Update(a.ID, Patch{ReviewReset: []string{"colour"}}); err == nil {
		t.Error("unknown field reset")
	}
	// Kept across a reopen.
	r2, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := r2.Get(a.ID); p.Review.Rounds != 5 || p.Review.Auto == nil || *p.Review.Auto {
		t.Fatalf("reopened: %+v", p.Review)
	}
	// Back to the general settings, some fields, then the rest.
	got, err = r2.Update(a.ID, Patch{ReviewReset: []string{ReviewFieldAuto, ReviewFieldRounds}})
	if err != nil {
		t.Fatal(err)
	}
	if res := got.Review.Resolve(def); !res.Auto || res.Rounds != 4 || !res.Merge {
		t.Fatalf("partly reset: %+v", res)
	}
	got, err = r2.Update(a.ID, Patch{ReviewReset: []string{ReviewFieldAgent, ReviewFieldMerge, ReviewFieldLearnings}})
	if err != nil || got.Review != (Review{}) {
		t.Fatalf("reset: %+v, %v", got.Review, err)
	}
}

// The general model goes with the general agent; a project sets its own,
// or resets it.
func TestUpdateReviewModel(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	a, _ := r.Add(t.TempDir(), "api")
	def := settings.Review{Agent: "claude", Model: "opus", Rounds: 3, Learnings: LearningsApprove}
	if got := a.Review.Resolve(def); got.Model != "opus" {
		t.Fatalf("inherited: %+v", got)
	}
	// Another agent of its own: that agent's default, not opus.
	got, err := r.Update(a.ID, Patch{ReviewProfile: ptr("opencode")})
	if err != nil || got.Review.Resolve(def).Model != "" {
		t.Fatalf("own agent: %+v, %v", got.Review, err)
	}
	// The same agent as the general one keeps the general model.
	if got, err = r.Update(a.ID, Patch{ReviewProfile: ptr("claude")}); err != nil || got.Review.Resolve(def).Model != "opus" {
		t.Fatalf("same agent: %+v, %v", got.Review, err)
	}
	if got, err = r.Update(a.ID, Patch{ReviewModel: ptr(" sonnet ")}); err != nil || got.Review.Resolve(def).Model != "sonnet" {
		t.Fatalf("own model: %+v, %v", got.Review, err)
	}
	for _, bad := range []string{"-x", "a b"} {
		if _, err := r.Update(a.ID, Patch{ReviewModel: ptr(bad)}); err == nil {
			t.Errorf("model %q accepted", bad)
		}
	}
	// The session's own agent: no model.
	if got, err = r.Update(a.ID, Patch{ReviewProfile: ptr("")}); err != nil || got.Review.Resolve(def).Model != "" {
		t.Fatalf("session's agent: %+v, %v", got.Review, err)
	}
	if got, err = r.Update(a.ID, Patch{ReviewReset: []string{ReviewFieldAgent, ReviewFieldModel}}); err != nil || got.Review != (Review{}) {
		t.Fatalf("reset: %+v, %v", got.Review, err)
	}
}
