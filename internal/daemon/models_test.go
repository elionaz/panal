package daemon_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/protocol"
)

// A model chosen at spawn goes on the command line after the profile's
// arguments, shows in the session row and is asked for again on resume.
func TestSpawnWithModel(t *testing.T) {
	c, p, stop := startDaemon(t)
	ctx := ctxT(t)
	script := filepath.Join(p.ConfigDir, "fakeagent")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho \"ARGV: $*\"\nexec cat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfiles(t, p.Profiles(), "- id: fake\n  cmd: "+script+"\n  args: [\"--fast\"]\n  model_flag: --model\n  resume_args: [\"--continue\"]\n")
	setRestore(t, p, "ask")
	if _, err := c.RescanProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	proj, err := c.ProjectAdd(ctx, t.TempDir(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"-x", "--dangerously-skip-permissions", "two words", "a\nb", strings.Repeat("m", 201)} {
		if _, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "fake", Model: bad}); err == nil {
			t.Fatalf("model %q accepted", bad)
		}
	}
	// A profile without a model flag takes no model.
	if _, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "cat", Model: "sonnet"}); err == nil || !strings.Contains(err.Error(), "model_flag") {
		t.Fatalf("cat with a model: %v", err)
	}
	s, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "fake", Model: " sonnet ", Cols: 100, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Args, []string{"--fast", "--model", "sonnet"}) || s.Model != "sonnet" {
		t.Fatalf("spawned args %q model %q", s.Args, s.Model)
	}
	if r := readRecords(t, p); len(r) != 1 || r[0].LaunchModel != "sonnet" {
		t.Fatalf("records: %+v", r)
	}
	// The agent's default: no flag.
	d, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "fake"})
	if err != nil || !slices.Equal(d.Args, []string{"--fast"}) {
		t.Fatalf("default args %q %v", d.Args, err)
	}
	stop()

	c, stop = restartDaemon(t, p)
	defer stop()
	if _, err := c.Resume(ctxT(t), s.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := findSession(t, c, s.ID).Args; !slices.Equal(got, []string{"--fast", "--model", "sonnet", "--continue"}) {
		t.Fatalf("resumed args %q", got)
	}
}

// profile.models runs the profile's models command (no shell), caches
// the list and asks again on refresh; a failure is reported in the result.
func TestProfileModels(t *testing.T) {
	c, p, stop := startDaemon(t)
	defer stop()
	ctx := ctxT(t)
	count := filepath.Join(t.TempDir(), "count")
	script := filepath.Join(p.ConfigDir, "lister")
	body := "#!/bin/sh\n[ \"$1\" = list ] || exit 3\necho x >> " + count + "\nprintf 'Available models\\n\\nauto - Auto\\nacme/fast-1 - Fast 1\\nacme/big-2\\n'\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	writeProfiles(t, p.Profiles(), "- id: lister\n  cmd: "+script+"\n  model_flag: -m\n  models_cmd: [list]\n"+
		"- id: broken\n  cmd: "+script+"\n  model_flag: -m\n  models_cmd: [nope]\n"+
		"- id: typed\n  cmd: "+script+"\n  model_flag: --model\n")
	if _, err := c.RescanProfiles(ctx); err != nil {
		t.Fatal(err)
	}
	runs := func() int {
		b, _ := os.ReadFile(count)
		return strings.Count(string(b), "x")
	}
	m, err := c.ProfileModels(ctx, protocol.ProfileModelsParams{ProfileID: "lister"})
	if err != nil || !m.TakesModel || !m.Listed || m.Error != "" || len(m.Models) != 3 {
		t.Fatalf("models %+v %v", m, err)
	}
	if m.Models[1].ID != "acme/fast-1" || m.Models[1].Name != "Fast 1" || m.Models[1].Group != "acme" || m.FetchedAt.IsZero() {
		t.Fatalf("model %+v", m.Models[1])
	}
	if _, err := c.ProfileModels(ctx, protocol.ProfileModelsParams{ProfileID: "lister"}); err != nil || runs() != 1 {
		t.Fatalf("not cached: %d runs, %v", runs(), err)
	}
	time.Sleep(10 * time.Millisecond)
	if r, err := c.ProfileModels(ctx, protocol.ProfileModelsParams{ProfileID: "lister", Refresh: true}); err != nil || runs() != 2 || !r.FetchedAt.After(m.FetchedAt) {
		t.Fatalf("refresh: %d runs, %v", runs(), err)
	}
	if b, err := c.ProfileModels(ctx, protocol.ProfileModelsParams{ProfileID: "broken"}); err != nil || b.Error == "" || !b.TakesModel || len(b.Models) != 0 {
		t.Fatalf("broken %+v %v", b, err)
	}
	if ty, err := c.ProfileModels(ctx, protocol.ProfileModelsParams{ProfileID: "typed"}); err != nil || !ty.TakesModel || ty.Listed {
		t.Fatalf("typed %+v %v", ty, err)
	}
	if n, err := c.ProfileModels(ctx, protocol.ProfileModelsParams{ProfileID: "cat"}); err != nil || n.TakesModel {
		t.Fatalf("cat %+v %v", n, err)
	}
	if _, err := c.ProfileModels(ctx, protocol.ProfileModelsParams{ProfileID: "nope"}); err == nil {
		t.Fatal("unknown profile listed")
	}
}
