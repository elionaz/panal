package daemon_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/paths"
	"github.com/elionaz/panal/internal/profile"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/settings"
)

// repoAt makes a git repository at dir with origin remote.
func repoAt(t *testing.T, dir, remote string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitT(t, dir, "init", "-q", "-b", "main")
	if remote != "" {
		gitT(t, dir, "remote", "add", "origin", remote)
	}
	return dir
}

// homeDaemon runs a daemon on fresh paths with files written first.
func homeDaemon(t *testing.T, files map[string]string) (*client.Client, paths.Paths, func()) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "agt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	p := paths.In(dir)
	for name, data := range files {
		f := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(f), 0o700)
		if err := os.WriteFile(f, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c, stop := startDaemonIn(t, p, func(daemon.Notification) {})
	return c, p, stop
}

func saveTopic(t *testing.T, c *client.Client, title string, projects []string) {
	t.Helper()
	err := c.Call(ctxT(t), protocol.MethodInstructionsSave, protocol.InstructionsSaveParams{
		Topic: protocol.InstructionTopic{Title: title, Load: "always", Enabled: true, Projects: projects, Body: title + " body"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func topics(t *testing.T, c *client.Client) map[string]protocol.InstructionTopic {
	t.Helper()
	in, err := c.Instructions(ctxT(t), "")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]protocol.InstructionTopic{}
	for _, x := range in.Topics {
		out[x.Slug] = x
	}
	return out
}

func readFiles(t *testing.T, fs ...string) [][]byte {
	t.Helper()
	var out [][]byte
	for _, f := range fs {
		b, _ := os.ReadFile(f)
		out = append(out, b)
	}
	return out
}

func TestConfigExportImport(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	ctx := ctxT(t)

	// Computer A: three projects, settings, a custom agent, instructions
	// and learnings.
	app := repoAt(t, filepath.Join(home, "Dev", "app"), "https://github.com/acme/app.git")
	lib := repoAt(t, filepath.Join(home, "Dev", "lib"), "git@github.com:acme/lib.git")
	gone := repoAt(t, t.TempDir(), "https://github.com/acme/gone.git")
	a, pa, stopA := homeDaemon(t, map[string]string{
		"settings.yaml": "ui:\n  language: es\nbrowser:\n  path: /opt/chrome\nnotify:\n  enabled: false\n  sound: false\n",
		"profiles.yaml": testProfiles + "- id: mine\n  cmd: " + filepath.Join(home, "bin", "agent") + "\n",
	})
	defer stopA()
	add := func(dir, name string) project.Project {
		p, err := a.ProjectAdd(ctx, dir, name)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	pApp, pLib, pGone := add(app, "app"), add(lib, "lib"), add(gone, "gone")
	teal, on := "teal", true
	if err := a.Call(ctx, protocol.MethodProjectUpdate, protocol.ProjectUpdateParams{ID: pApp.ID, Color: &teal, ReviewAuto: &on}, nil); err != nil {
		t.Fatal(err)
	}
	saveTopic(t, a, "Git", []string{pApp.ID})
	saveTopic(t, a, "Only gone", []string{pGone.ID})
	saveTopic(t, a, "Everywhere", nil)
	// Learnings are loaded at start: written, then A restarted.
	stopA()
	now := time.Now().UTC()
	learn, _ := json.Marshal([]protocol.Learning{
		{ID: "l1", ProjectID: pApp.ID, Text: "run the tests first", State: protocol.LearningAccepted, At: now},
		{ID: "l2", ProjectID: pLib.ID, Text: "no force push", State: protocol.LearningRejected, At: now},
		{ID: "l3", ProjectID: pGone.ID, Text: "gone lesson", State: protocol.LearningAccepted, At: now},
	})
	if err := os.WriteFile(pa.Learnings(), learn, 0o600); err != nil {
		t.Fatal(err)
	}
	a, stopA = startDaemonIn(t, pa, func(daemon.Notification) {})
	defer stopA()

	b0, err := a.ConfigExport(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var exported settings.Settings
	if err := json.Unmarshal(b0.Settings, &exported); err != nil || b0.Version != protocol.ConfigFormat ||
		exported.Browser.Path != "" || exported.UI.Language != "es" {
		t.Fatalf("exported settings: %s (%v)", b0.Settings, err)
	}
	if i := slices.IndexFunc(b0.Profiles, func(e profile.Entry) bool { return e.ID == "mine" }); i < 0 || b0.Profiles[i].Cmd != "~/bin/agent" {
		t.Fatalf("exported profiles: %+v", b0.Profiles)
	}
	if len(b0.Projects) != 3 || b0.Projects[0].Remote != "github.com/acme/app" || b0.Projects[0].Path != "~/Dev/app" ||
		b0.Projects[1].Remote != "github.com/acme/lib" || b0.Projects[0].Color != "teal" {
		t.Fatalf("exported projects: %+v", b0.Projects)
	}
	if len(b0.Learnings) != 3 {
		t.Fatalf("exported learnings: %+v", b0.Learnings)
	}
	for _, x := range b0.Instructions {
		if strings.HasPrefix(x.Slug, "learnings-") {
			t.Fatalf("a learnings topic was exported: %s", x.Slug)
		}
	}
	// Through JSON, as the file carries it.
	data, _ := json.Marshal(b0)
	var bundle protocol.ConfigBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		t.Fatal(err)
	}

	// Computer B: the app repository in another folder (an ssh URL), a
	// local agent, instruction and browser.
	appB := repoAt(t, filepath.Join(home, "Code", "app-here"), "git@github.com:acme/app.git")
	b, pb, stopB := homeDaemon(t, map[string]string{
		"settings.yaml": "browser:\n  path: /usr/bin/chromium\nnotify:\n  enabled: false\n",
		"profiles.yaml": testProfiles + "- id: localonly\n  cmd: /bin/echo\n",
	})
	defer stopB()
	pAppB, err := b.ProjectAdd(ctx, appB, "app-here")
	if err != nil {
		t.Fatal(err)
	}
	saveTopic(t, b, "Local", nil)

	files := []string{pb.Settings(), pb.Profiles(), pb.Projects(), pb.Learnings()}
	before := readFiles(t, files...)
	dry, err := b.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: bundle, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.EqualFunc(before, readFiles(t, files...), bytes.Equal) {
		t.Fatal("a dry run wrote files")
	}
	if _, err := os.Stat(filepath.Join(pb.ConfigDir, "backups")); err == nil {
		t.Fatal("a dry run made a backup")
	}
	status := func(r protocol.ConfigImportResult) string {
		var s []string
		for _, p := range r.Projects {
			s = append(s, p.Name+":"+p.Status+":"+p.By)
		}
		return strings.Join(s, " ")
	}
	if got := status(dry); got != "app:matched:remote lib:added:home gone:missing:" {
		t.Fatalf("projects: %s", got)
	}
	if dry.Mode != protocol.ConfigMerge || dry.SkippedLearnings != 1 || !slices.Contains(dry.Settings, "ui.language") ||
		slices.Contains(dry.Settings, "browser.path") || !slices.Contains(dry.Profiles.Added, "mine") || len(dry.Profiles.Removed) != 0 {
		t.Fatalf("dry run: %+v", dry)
	}

	// Merge.
	res, err := b.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: bundle})
	if err != nil {
		t.Fatal(err)
	}
	if status(res) != status(dry) || res.Backup == "" {
		t.Fatalf("merge: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(res.Backup, "settings.yaml")); err != nil {
		t.Fatalf("backup: %v", err)
	}
	st, err := b.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.UI.Language != "es" || st.Browser.Path != "/usr/bin/chromium" || st.Notify.Sound {
		t.Fatalf("settings after merge: %+v %+v %+v", st.UI, st.Browser, st.Notify)
	}
	profs, _ := os.ReadFile(pb.Profiles())
	if !strings.Contains(string(profs), "id: localonly") || !strings.Contains(string(profs), "cmd: "+filepath.Join(home, "bin", "agent")) {
		t.Fatalf("profiles after merge:\n%s", profs)
	}
	list, _ := b.ProjectList(ctx)
	byName := map[string]project.Project{}
	for _, p := range list {
		byName[p.Name] = p
	}
	if p := byName["app"]; p.ID != pAppB.ID || p.Path != appB || p.Color != "teal" || p.Review.Auto == nil || !*p.Review.Auto {
		t.Fatalf("app after merge: %+v (all %+v)", p, list)
	}
	if p, ok := byName["lib"]; !ok || p.Path != lib {
		t.Fatalf("lib not added: %+v", list)
	}
	if _, ok := byName["gone"]; ok {
		t.Fatal("a missing project was added")
	}
	tp := topics(t, b)
	if g := tp["git"]; !slices.Equal(g.Projects, []string{pAppB.ID}) || !g.Enabled {
		t.Fatalf("git topic: %+v", g)
	}
	if g := tp["only-gone"]; g.Enabled || !slices.Equal(g.Projects, []string{pGone.ID}) {
		t.Fatalf("a topic of a project not found: %+v", g)
	}
	if _, ok := tp["local"]; !ok {
		t.Fatal("merge removed a local topic")
	}
	if l := tp["learnings-"+pAppB.ID]; !strings.Contains(l.Body, "run the tests first") {
		t.Fatalf("learnings topic: %+v", l)
	}
	ls, _ := b.Learnings(ctx, "", "")
	if len(ls) != 2 {
		t.Fatalf("learnings after merge: %+v", ls)
	}

	// Merging again changes nothing.
	again, err := b.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: bundle, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Settings)+len(again.Profiles.Added)+len(again.Profiles.Changed)+len(again.Instructions.Added)+
		len(again.Instructions.Changed)+len(again.Learnings.Added)+len(again.Learnings.Changed) != 0 {
		t.Fatalf("a second merge would change: %+v", again)
	}
	for _, p := range again.Projects {
		if p.Changed {
			t.Fatalf("a second merge would change %s", p.Name)
		}
	}

	// Replace: what only B has goes, its projects stay.
	rep, err := b.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: bundle, Mode: protocol.ConfigReplace})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rep.Profiles.Removed, "localonly") || !slices.Contains(rep.Instructions.Removed, "local") {
		t.Fatalf("replace: %+v", rep)
	}
	profs, _ = os.ReadFile(pb.Profiles())
	if strings.Contains(string(profs), "localonly") {
		t.Fatalf("replace kept a local agent:\n%s", profs)
	}
	tp = topics(t, b)
	if _, ok := tp["local"]; ok {
		t.Fatal("replace kept a local topic")
	}
	if _, ok := tp["learnings-"+pAppB.ID]; !ok {
		t.Fatal("replace removed the learnings topic")
	}
	if list, _ := b.ProjectList(ctx); len(list) != 2 {
		t.Fatalf("replace changed the projects: %+v", list)
	}

	// A file panal can't read changes nothing.
	before = readFiles(t, files...)
	if _, err := b.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: protocol.ConfigBundle{}}); err == nil {
		t.Fatal("a bundle without a version was imported")
	}
	bad := bundle
	bad.Instructions = append(slices.Clone(bad.Instructions), protocol.InstructionTopic{Slug: "x", Title: "", Load: "always"})
	if _, err := b.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: bad}); err == nil {
		t.Fatal("a bad topic was imported")
	}
	if !slices.EqualFunc(before, readFiles(t, files...), bytes.Equal) {
		t.Fatal("a rejected import wrote files")
	}

	// A folder picked for the missing project adds it.
	picked := repoAt(t, t.TempDir(), "")
	r2, err := b.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: bundle, Paths: map[string]string{pGone.ID: picked}})
	if err != nil {
		t.Fatal(err)
	}
	if got := status(r2); !strings.Contains(got, "gone:added:path") || r2.SkippedLearnings != 0 {
		t.Fatalf("picked folder: %s %+v", got, r2)
	}
	tp = topics(t, b)
	if g := tp["only-gone"]; !g.Enabled || len(g.Projects) != 1 || g.Projects[0] == pGone.ID {
		t.Fatalf("topic of the picked project: %+v", g)
	}
}

// TestConfigImportRejects: what an import can't apply is refused in the
// preview, before anything is written, and what it takes is normalised.
func TestConfigImportRejects(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	ctx := ctxT(t)
	app := repoAt(t, filepath.Join(home, "Code", "app"), "git@github.com:acme/app.git")
	other := repoAt(t, t.TempDir(), "")
	c, p, stop := homeDaemon(t, map[string]string{
		"settings.yaml": "notify:\n  enabled: true\n  sound: false\nmessages:\n  enabled: true\nhistory:\n  enabled: true\n",
	})
	defer stop()
	pApp, err := c.ProjectAdd(ctx, app, "app")
	if err != nil {
		t.Fatal(err)
	}
	files := []string{p.Settings(), p.Profiles(), p.Projects(), p.Learnings()}
	base := protocol.ConfigBundle{Version: 1, Projects: []protocol.ConfigProject{
		{ID: "a", Name: "app", Remote: "github.com/acme/app"},
		{ID: "b", Name: "web", Remote: "github.com/acme/web"},
	}}
	refused := func(name string, b protocol.ConfigBundle, paths map[string]string, want string) {
		t.Helper()
		before := readFiles(t, files...)
		for _, dry := range []bool{true, false} {
			_, err := c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: b, DryRun: dry, Paths: paths})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("%s (dry run %v): %v, want %q", name, dry, err, want)
			}
		}
		if !slices.EqualFunc(before, readFiles(t, files...), bytes.Equal) {
			t.Fatalf("%s: a refused import wrote files", name)
		}
	}

	// Two projects of the file on one folder.
	refused("same folder", base, map[string]string{"a": other, "b": other}, "can't both go to")
	refused("picked a matched one", base, map[string]string{"a": app, "b": app}, "can't both go to")
	// A folder picked for one is not matched by remote for another.
	r, err := c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: base, DryRun: true, Paths: map[string]string{"b": app}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Projects[0].Status != protocol.ConfigProjectMissing || r.Projects[1].LocalID != pApp.ID {
		t.Fatalf("picked folder vs remote: %+v", r.Projects)
	}

	// Project settings panal would reject.
	for name, bp := range map[string]protocol.ConfigProject{
		"unknown color": {Color: "nope"},
		"empty name":    {Name: " "},
		"long name":     {Name: strings.Repeat("x", 81)},
		"bad messages":  {Messages: "loud"},
		"bad rounds":    {Review: project.Review{Rounds: 99}},
		"bad fix":       {Review: project.Review{Fix: "sometimes"}},
	} {
		b := base
		b.Projects = slices.Clone(base.Projects)
		bp.ID = "b"
		if bp.Name == "" {
			bp.Name = "web"
		}
		b.Projects[1] = bp
		refused(name, b, nil, "project")
	}

	// Learnings panal can't keep.
	for name, l := range map[string]protocol.Learning{
		"unknown state": {ProjectID: "a", Text: "x", State: "weird"},
		"no text":       {ProjectID: "a", Text: "  ", State: protocol.LearningAccepted},
	} {
		b := base
		b.Learnings = []protocol.Learning{l}
		refused(name, b, nil, "learnings")
	}

	// Settings the file lacks keep this computer's values.
	b := base
	b.Settings = json.RawMessage(`{"notify":{"sound":true}}`)
	r, err = c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: b})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Settings, []string{"notify.sound"}) {
		t.Fatalf("settings changed: %v", r.Settings)
	}
	st, _ := c.Settings(ctx)
	if !st.Notify.Enabled || !st.Notify.Sound || !st.Messages.Enabled || !st.History.Enabled {
		t.Fatalf("settings after a partial file: %+v %+v %+v", st.Notify, st.Messages, st.History)
	}
	b.Settings = json.RawMessage(`{}`)
	if r, err = c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: b, DryRun: true}); err != nil || len(r.Settings) != 0 {
		t.Fatalf("empty settings would change %v (%v)", r.Settings, err)
	}

	// A learning's text becomes one paragraph, and it gets an id.
	b = base
	b.Learnings = []protocol.Learning{{ProjectID: "a", Text: "run\n\n  the tests\nfirst", State: protocol.LearningAccepted, At: time.Now()}}
	if _, err := c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: b}); err != nil {
		t.Fatal(err)
	}
	ls, _ := c.Learnings(ctx, "", "")
	if len(ls) != 1 || ls[0].Text != "run the tests first" || ls[0].ID == "" || ls[0].ProjectID != pApp.ID {
		t.Fatalf("learnings: %+v", ls)
	}

	// A learning of a project the file doesn't have is skipped.
	b.Learnings = []protocol.Learning{{ProjectID: "zz", Text: "x", State: protocol.LearningAccepted}}
	if r, err = c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: b, DryRun: true}); err != nil || r.SkippedLearnings != 1 {
		t.Fatalf("unknown project's learning: skipped %d (%v)", r.SkippedLearnings, err)
	}

	// At most learningKeep (200) per project; the oldest rejected go first.
	const learningKeep = 200
	b.Learnings = nil
	at := time.Now()
	for i := range learningKeep + 5 {
		st := protocol.LearningAccepted
		if i < 5 {
			st = protocol.LearningRejected
		}
		at = at.Add(time.Second)
		b.Learnings = append(b.Learnings, protocol.Learning{ProjectID: "a", Text: fmt.Sprintf("rule %d", i), State: st, At: at})
	}
	if _, err := c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: b, Mode: protocol.ConfigReplace}); err != nil {
		t.Fatal(err)
	}
	ls, _ = c.Learnings(ctx, "", "")
	if len(ls) != learningKeep || slices.ContainsFunc(ls, func(l protocol.Learning) bool { return l.State == protocol.LearningRejected }) {
		t.Fatalf("after %d learnings: %d kept", learningKeep+5, len(ls))
	}

	// A project here already has the file's name: this one keeps its own.
	if _, err := c.ProjectAdd(ctx, other, "web"); err != nil {
		t.Fatal(err)
	}
	b = base
	b.Projects = []protocol.ConfigProject{{ID: "a", Name: "web", Remote: "github.com/acme/app", Color: "blue"}}
	if _, err := c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: b}); err != nil {
		t.Fatal(err)
	}
	ps, err := c.ProjectList(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(ps, func(p project.Project) bool { return p.ID == pApp.ID }); i < 0 || ps[i].Name != "app" || ps[i].Color != "blue" {
		t.Fatalf("name taken: %+v", ps)
	}
}

// TestConfigExportAfterRemove: an export taken after a project with
// learnings was removed imports cleanly.
func TestConfigExportAfterRemove(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	ctx := ctxT(t)
	app := repoAt(t, filepath.Join(home, "Code", "app"), "git@github.com:acme/app.git")
	c, _, stop := homeDaemon(t, nil)
	defer stop()
	pr, err := c.ProjectAdd(ctx, app, "app")
	if err != nil {
		t.Fatal(err)
	}
	b := protocol.ConfigBundle{Version: 1,
		Projects:  []protocol.ConfigProject{{ID: "a", Name: "app", Remote: "github.com/acme/app"}},
		Learnings: []protocol.Learning{{ProjectID: "a", Text: "x", State: protocol.LearningAccepted}}}
	if _, err := c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: b}); err != nil {
		t.Fatal(err)
	}
	if err := c.ProjectRemove(ctx, pr.ID); err != nil {
		t.Fatal(err)
	}
	out, err := c.ConfigExport(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Projects) != 0 || len(out.Learnings) != 0 {
		t.Fatalf("export after remove: %d projects, %d learnings", len(out.Projects), len(out.Learnings))
	}
	if _, err := c.ConfigImport(ctx, protocol.ConfigImportParams{Bundle: out, DryRun: true}); err != nil {
		t.Fatalf("importing panal's own export: %v", err)
	}
}
