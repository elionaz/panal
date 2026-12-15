package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReviewSettings(t *testing.T) {
	want := Review{Rounds: DefaultReviewRounds, Learnings: LearningsApprove, Fix: FixOff}
	if d := Defaults().Review; d != want {
		t.Fatalf("defaults: %+v", d)
	}
	path := filepath.Join(t.TempDir(), "settings.yaml")
	os.WriteFile(path, []byte("review:\n  auto: true\n  agent: \" codex \"\n  rounds: 5\n  merge: true\n  learnings: auto\n  fix: ask\n  fix_agent: claude\n"), 0o600)
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Review{Auto: true, Agent: "codex", Rounds: 5, Merge: true, Learnings: LearningsAuto, Fix: FixAsk, FixAgent: "claude"}); s.Review != want {
		t.Fatalf("loaded: %+v", s.Review)
	}
	// Out of range or unknown values: the defaults.
	os.WriteFile(path, []byte("review:\n  rounds: 99\n  learnings: maybe\n  fix: sometimes\n"), 0o600)
	if s, _ := Load(path); s.Review.Rounds != DefaultReviewRounds || s.Review.Learnings != LearningsApprove || s.Review.Fix != FixOff {
		t.Fatalf("normalized: %+v", s.Review)
	}
	s.Review = Review{Auto: true, Agent: "claude", Model: "opus", Rounds: 2, Learnings: LearningsOff, Fix: FixAuto, FixAgent: "codex", Block: true}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(path); got.Review != s.Review {
		t.Fatalf("round trip: %+v", got.Review)
	}
	// A model only goes with an agent.
	s.Review = Review{Model: "opus", Rounds: 2, Learnings: LearningsOff}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(path); got.Review.Model != "" {
		t.Fatalf("model without agent: %+v", got.Review)
	}
}
