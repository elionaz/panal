package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/instructions"
	"github.com/elionaz/panal/internal/profile"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/settings"
	"github.com/elionaz/panal/internal/version"
)

// Moving the configuration to another computer (config.export /
// config.import, docs/configuration.md): one JSON file with the settings
// (without what belongs to the machine), the user's profile entries, the
// standing instructions, the projects and the reviewers' learnings.
// Projects are found on the other computer by their origin remote, and
// their ids translated, so instructions and learnings land on the right
// ones. An import first copies the files it touches to a backup folder.

// Bounds of a bundle, far above real use.
const (
	cfgMaxProfiles     = 500
	cfgMaxInstructions = 500
	cfgMaxProjects     = 1000
	cfgMaxLearnings    = 20000
	// cfgGitTimeout bounds reading one project's remote.
	cfgGitTimeout = 10 * time.Second
)

// learningsTopic reports whether slug is a project's learnings topic:
// panal writes it from the learnings, so it travels as learnings.
func learningsTopic(slug string) bool { return strings.HasPrefix(slug, "learnings-") }

// homeDir is the user's home ("" if unknown).
func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// tildify writes a path under home as "~/…".
func tildify(p, home string) string {
	if home == "" || p == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + filepath.ToSlash(rest)
	}
	return p
}

// untildify expands a leading "~" or "~/" with home.
func untildify(p, home string) string {
	if home == "" {
		return p
	}
	if p == "~" {
		return home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(home, filepath.FromSlash(rest))
	}
	return p
}

// mapEntryPaths applies f to an entry's command, arguments and
// environment values.
func mapEntryPaths(e profile.Entry, f func(string) string) profile.Entry {
	e.Cmd = f(e.Cmd)
	if e.Args != nil {
		args := make([]string, len(*e.Args))
		for i, a := range *e.Args {
			args[i] = f(a)
		}
		e.Args = &args
	}
	if e.Env != nil {
		env := make(map[string]string, len(*e.Env))
		for k, v := range *e.Env {
			env[k] = f(v)
		}
		e.Env = &env
	}
	return e
}

// projectRemote is the RemoteKey of dir's origin ("" if none).
func projectRemote(dir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), cfgGitTimeout)
	defer cancel()
	u, err := gitx.RemoteURL(ctx, dir, "origin")
	if err != nil {
		return ""
	}
	return gitx.RemoteKey(u)
}

// portableSettings is st without what belongs to this machine: the
// browser's executable, and a worktree folder outside the home.
func portableSettings(st settings.Settings, home string) settings.Settings {
	st.Browser.Path = ""
	if wd := tildify(st.Git.WorktreeDir, home); strings.HasPrefix(wd, "~") {
		st.Git.WorktreeDir = wd
	} else {
		st.Git.WorktreeDir = ""
	}
	return st
}

func (s *Server) configExport() (protocol.ConfigBundle, error) {
	home := homeDir()
	b := protocol.ConfigBundle{Version: protocol.ConfigFormat, ExportedAt: time.Now().UTC().Truncate(time.Second),
		PanalVersion: version.Version, Profiles: []profile.Entry{}, Instructions: []protocol.InstructionTopic{},
		Projects: []protocol.ConfigProject{}, Learnings: []protocol.Learning{}}

	st, err := settings.Load(s.cfg.Paths.Settings())
	if err != nil {
		return b, fmt.Errorf("settings: %w", err)
	}
	st = portableSettings(st, home)
	if b.Settings, err = json.Marshal(st); err != nil {
		return b, fmt.Errorf("settings: %w", err)
	}

	es, err := profile.ReadEntries(s.cfg.Paths.Profiles())
	if err != nil {
		return b, fmt.Errorf("profiles: %w", err)
	}
	for _, e := range es {
		b.Profiles = append(b.Profiles, mapEntryPaths(e, func(p string) string { return tildify(p, home) }))
	}

	ts, errs := s.instr().List()
	if len(errs) > 0 {
		return b, fmt.Errorf("instructions: %w", errors.Join(errs...))
	}
	for _, t := range ts {
		if !learningsTopic(t.Slug) {
			b.Instructions = append(b.Instructions, topicOut(t))
		}
	}

	exported := map[string]bool{}
	for _, p := range s.projects.List() {
		exported[p.ID] = true
		b.Projects = append(b.Projects, protocol.ConfigProject{ID: p.ID, Name: p.Name, Color: p.Color, Icon: p.Icon,
			Messages: p.Messages, Review: p.Review, Remote: projectRemote(p.Path), Path: tildify(p.Path, home)})
	}

	// Learnings of the projects exported (a removed project's stay in
	// the book, but there is nothing to attach them to).
	s.learn.mu.Lock()
	for _, l := range s.learn.list {
		if !exported[l.ProjectID] {
			continue
		}
		l.Dropped = false
		b.Learnings = append(b.Learnings, l)
	}
	s.learn.mu.Unlock()
	return b, nil
}

// checkBundle rejects a bundle panal can't apply, before anything is
// written.
func checkBundle(b protocol.ConfigBundle) error {
	switch {
	case b.Version == 0:
		return errors.New("not a panal configuration file (no version)")
	case b.Version > protocol.ConfigFormat:
		return fmt.Errorf("the file is format %d; this panal reads up to %d: update panal", b.Version, protocol.ConfigFormat)
	case len(b.Profiles) > cfgMaxProfiles, len(b.Instructions) > cfgMaxInstructions,
		len(b.Projects) > cfgMaxProjects, len(b.Learnings) > cfgMaxLearnings:
		return errors.New("the file is too large")
	}
	if len(b.Settings) > 0 {
		st, err := bundleSettings(b.Settings, settings.Defaults())
		if err != nil {
			return err
		}
		if _, err := profile.CheckModel(st.Review.Model); err != nil {
			return fmt.Errorf("settings: review model: %w", err)
		}
	}
	data, err := profile.Marshal(b.Profiles)
	if err != nil {
		return fmt.Errorf("profiles: %w", err)
	}
	if _, err := profile.Parse(data); err != nil {
		return fmt.Errorf("profiles: %w", err)
	}
	seen := map[string]bool{}
	for _, t := range b.Instructions {
		switch {
		case !instructions.ValidSlug(t.Slug) || learningsTopic(t.Slug):
			return fmt.Errorf("instructions: invalid topic %q", t.Slug)
		case seen[t.Slug]:
			return fmt.Errorf("instructions: topic %q twice", t.Slug)
		}
		seen[t.Slug] = true
		if err := instructions.Check(topicIn(t)); err != nil {
			return fmt.Errorf("instructions: %s: %w", t.Slug, err)
		}
	}
	ids := map[string]bool{}
	for _, p := range b.Projects {
		if p.ID == "" || ids[p.ID] {
			return fmt.Errorf("projects: missing or repeated id %q", p.ID)
		}
		ids[p.ID] = true
		patch := projectPatch(p)
		if err := project.CheckPatch(patch); err != nil {
			return fmt.Errorf("project %q: %w", p.Name, err)
		}
	}
	for _, l := range b.Learnings {
		switch {
		case l.State != protocol.LearningPending && l.State != protocol.LearningAccepted && l.State != protocol.LearningRejected:
			return fmt.Errorf("learnings: unknown state %q", l.State)
		case cleanLearning(l.Text) == "":
			return errors.New("learnings: one has no text")
		}
		// A project the file doesn't have: skipped on import, like a
		// project not found here.
	}
	return nil
}

// bundleSettings is base with the keys the file's settings have.
func bundleSettings(raw json.RawMessage, base settings.Settings) (settings.Settings, error) {
	if err := json.Unmarshal(raw, &base); err != nil {
		return base, fmt.Errorf("settings: %w", err)
	}
	return base, nil
}

// projectPatch makes a project's settings exactly bp's.
func projectPatch(bp protocol.ConfigProject) project.Patch {
	patch := reviewPatch(bp.Review)
	patch.Name, patch.Color, patch.Icon, patch.Messages = &bp.Name, &bp.Color, &bp.Icon, &bp.Messages
	return patch
}

func topicIn(t protocol.InstructionTopic) instructions.Topic {
	return instructions.Topic{Slug: t.Slug, Title: t.Title, Description: t.Description, Load: t.Load,
		Projects: slices.Clone(t.Projects), Enabled: t.Enabled, Order: t.Order, Body: t.Body}
}

// cfgMatch is where a bundle project lands on this computer.
type cfgMatch struct {
	res   protocol.ConfigProjectResult
	local project.Project // matched: the project; added: Path only
}

// matchProjects finds each bundle project here: the folder picked for it,
// a project with the same remote, or the same folder under the home with
// that remote (to be added). Folders picked are claimed first, so a
// project matched by remote can't be one picked for another; two
// projects of the file never land on the same project or folder.
func (s *Server) matchProjects(b protocol.ConfigBundle, paths map[string]string, home string) ([]cfgMatch, error) {
	locals := s.projects.List()
	remotes := map[string]string{} // local id → remote key, read once
	remoteOf := func(p project.Project) string {
		r, ok := remotes[p.ID]
		if !ok {
			r = projectRemote(p.Path)
			remotes[p.ID] = r
		}
		return r
	}
	byPath := func(dir string) (project.Project, bool) {
		for _, p := range locals {
			if p.Path == dir {
				return p, true
			}
		}
		return project.Project{}, false
	}
	claimed := map[string]string{} // local id or folder → the bundle project's name
	out := make([]cfgMatch, len(b.Projects))
	for i, bp := range b.Projects {
		out[i] = cfgMatch{res: protocol.ConfigProjectResult{ID: bp.ID, Name: bp.Name, Remote: bp.Remote, Status: protocol.ConfigProjectMissing}}
	}
	found := func(m *cfgMatch, p project.Project, by string) {
		claimed[p.ID], claimed[p.Path] = m.res.Name, m.res.Name
		m.local = p
		m.res.Status, m.res.By, m.res.LocalID, m.res.Path = protocol.ConfigProjectMatched, by, p.ID, p.Path
	}
	add := func(m *cfgMatch, dir, by string) {
		claimed[dir] = m.res.Name
		m.local = project.Project{Path: dir}
		m.res.Status, m.res.By, m.res.Path = protocol.ConfigProjectAdded, by, dir
	}
	// Picked folders first.
	for i, bp := range b.Projects {
		dir, ok := paths[bp.ID]
		if !ok || strings.TrimSpace(dir) == "" {
			continue
		}
		dir = filepath.Clean(untildify(strings.TrimSpace(dir), home))
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("the folder for %s must be absolute: %q", bp.Name, dir)
		}
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("the folder for %s is not a folder: %s", bp.Name, dir)
		}
		p, here := byPath(dir)
		key := dir
		if here {
			key = p.ID
		}
		if other, dup := claimed[key]; dup {
			return nil, fmt.Errorf("%s and %s can't both go to %s: pick another folder for one of them", other, bp.Name, dir)
		}
		if here {
			found(&out[i], p, "path")
		} else {
			add(&out[i], dir, "path")
		}
	}
	for i, bp := range b.Projects {
		m := &out[i]
		if m.res.Status != protocol.ConfigProjectMissing {
			continue
		}
		if bp.Remote != "" {
			for _, p := range locals {
				if _, taken := claimed[p.ID]; !taken && remoteOf(p) == bp.Remote {
					found(m, p, "remote")
					break
				}
			}
		}
		if m.res.Status == protocol.ConfigProjectMissing && strings.HasPrefix(bp.Path, "~") {
			dir := untildify(bp.Path, home)
			if _, taken := claimed[dir]; taken {
				continue
			}
			if fi, err := os.Stat(dir); err == nil && fi.IsDir() && (bp.Remote == "" || projectRemote(dir) == bp.Remote) {
				if p, ok := byPath(dir); !ok {
					add(m, dir, "home")
				} else if _, taken := claimed[p.ID]; !taken {
					found(m, p, "home")
				}
			}
		}
	}
	return out, nil
}

// flatten lists v's leaves as dotted keys → JSON values.
func flatten(prefix string, v any, out map[string]string) {
	if m, ok := v.(map[string]any); ok {
		for k, x := range m {
			key := k
			if prefix != "" {
				key = prefix + "." + k
			}
			flatten(key, x, out)
		}
		return
	}
	b, _ := json.Marshal(v)
	out[prefix] = string(b)
}

// settingsDiff is the keys whose values differ between a and b.
func settingsDiff(a, b settings.Settings) []string {
	leaves := func(st settings.Settings) map[string]string {
		var v any
		data, _ := json.Marshal(st)
		_ = json.Unmarshal(data, &v)
		out := map[string]string{}
		flatten("", v, out)
		return out
	}
	la, lb := leaves(a), leaves(b)
	var keys []string
	for k, x := range lb {
		if la[k] != x {
			keys = append(keys, k)
		}
	}
	for k := range la {
		if _, ok := lb[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func sameJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

// learningKey identifies a learning across computers.
func learningKey(projectID, text string) string { return projectID + "\x00" + normLearning(text) }

// learningName is a learning as listed in an import's changes.
func learningName(projectName, text string) string {
	return projectName + ": " + fitBytes(strings.Join(strings.Fields(text), " "), 60)
}

// reviewPatch makes a project's review settings exactly r.
func reviewPatch(r project.Review) project.Patch {
	var p project.Patch
	if r.Auto != nil {
		p.ReviewAuto = r.Auto
	} else {
		p.ReviewReset = append(p.ReviewReset, project.ReviewFieldAuto)
	}
	if r.ProfileID != nil {
		p.ReviewProfile = r.ProfileID
	} else {
		p.ReviewReset = append(p.ReviewReset, project.ReviewFieldAgent)
	}
	if r.Model != nil {
		p.ReviewModel = r.Model
	} else {
		p.ReviewReset = append(p.ReviewReset, project.ReviewFieldModel)
	}
	if r.AutoMerge != nil {
		p.ReviewAutoMerge = r.AutoMerge
	} else {
		p.ReviewReset = append(p.ReviewReset, project.ReviewFieldMerge)
	}
	if r.Block != nil {
		p.ReviewBlock = r.Block
	} else {
		p.ReviewReset = append(p.ReviewReset, project.ReviewFieldBlock)
	}
	if r.FixProfileID != nil {
		p.ReviewFixProfile = r.FixProfileID
	} else {
		p.ReviewReset = append(p.ReviewReset, project.ReviewFieldFixAgent)
	}
	p.ReviewRounds = new(r.Rounds)
	p.ReviewLearnings = new(r.Learnings)
	p.ReviewFix = new(r.Fix)
	return p
}

// projectConfigSame reports whether p already has bp's settings.
func projectConfigSame(p project.Project, bp protocol.ConfigProject) bool {
	return p.Name == bp.Name && p.Color == bp.Color && p.Icon == bp.Icon && p.Messages == bp.Messages &&
		reflect.DeepEqual(p.Review, bp.Review)
}

func (s *Server) configImport(p protocol.ConfigImportParams) (protocol.ConfigImportResult, error) {
	b := p.Bundle
	mode := p.Mode
	if mode == "" {
		mode = protocol.ConfigMerge
	}
	res := protocol.ConfigImportResult{Mode: mode, DryRun: p.DryRun, Settings: []string{},
		Profiles: emptyChanges(), Instructions: emptyChanges(), Learnings: emptyChanges()}
	if mode != protocol.ConfigMerge && mode != protocol.ConfigReplace {
		return res, fmt.Errorf("unknown mode %q (merge or replace)", mode)
	}
	if err := checkBundle(b); err != nil {
		return res, err
	}
	home := homeDir()

	// Projects.
	matches, err := s.matchProjects(b, p.Paths, home)
	if err != nil {
		return res, err
	}
	idMap := map[string]string{} // bundle id → local id ("" while to be added)
	names := map[string]string{} // bundle id → name
	for i, m := range matches {
		names[m.res.ID] = b.Projects[i].Name
		switch m.res.Status {
		case protocol.ConfigProjectMatched:
			idMap[m.res.ID] = m.local.ID
			matches[i].res.Changed = !projectConfigSame(m.local, b.Projects[i])
		case protocol.ConfigProjectAdded:
			idMap[m.res.ID] = ""
			matches[i].res.Changed = true
		}
	}

	// Settings.
	cur, err := settings.Load(s.cfg.Paths.Settings())
	if err != nil {
		return res, fmt.Errorf("settings: %w", err)
	}
	// The file's keys over this computer's settings (merge) or the
	// defaults (replace); what belongs to the machine stays.
	var next settings.Settings
	if len(b.Settings) > 0 {
		base := cur
		if mode == protocol.ConfigReplace {
			base = settings.Defaults()
		}
		if next, err = bundleSettings(b.Settings, base); err != nil {
			return res, err
		}
		next.Browser.Path = cur.Browser.Path
		if next.Git.WorktreeDir == "" {
			next.Git.WorktreeDir = cur.Git.WorktreeDir
		}
		res.Settings = settingsDiff(cur, next)
	}

	// Profiles.
	local, err := profile.ReadEntries(s.cfg.Paths.Profiles())
	if err != nil {
		return res, fmt.Errorf("profiles: %w", err)
	}
	incoming := make([]profile.Entry, len(b.Profiles))
	for i, e := range b.Profiles {
		incoming[i] = mapEntryPaths(e, func(x string) string { return untildify(x, home) })
	}
	nextProfiles := incoming
	if mode == protocol.ConfigMerge {
		nextProfiles = slices.Clone(local)
		for _, e := range incoming {
			if i := slices.IndexFunc(nextProfiles, func(x profile.Entry) bool { return x.ID == e.ID }); i >= 0 {
				nextProfiles[i] = e
			} else {
				nextProfiles = append(nextProfiles, e)
			}
		}
	}
	res.Profiles = diffBy(local, nextProfiles, func(e profile.Entry) string { return e.ID })

	// Instructions: project ids translated; one limited only to projects
	// not found here stays limited to them (it applies to none) and off.
	ts, errs := s.instr().List()
	if len(errs) > 0 {
		return res, fmt.Errorf("instructions: %w", errors.Join(errs...))
	}
	var curTopics []instructions.Topic
	for _, t := range ts {
		if !learningsTopic(t.Slug) {
			curTopics = append(curTopics, t)
		}
	}
	var putTopics []instructions.Topic
	for _, bt := range b.Instructions {
		t := topicIn(bt)
		if len(t.Projects) > 0 {
			var ids []string
			for _, id := range t.Projects {
				if lid, ok := idMap[id]; ok {
					ids = append(ids, cmpOrPending(lid, id))
				}
			}
			if len(ids) == 0 {
				t.Enabled = false
			} else {
				t.Projects = ids
			}
		}
		putTopics = append(putTopics, t)
	}
	nextTopics := putTopics
	if mode == protocol.ConfigMerge {
		nextTopics = slices.Clone(curTopics)
		for _, t := range putTopics {
			if i := slices.IndexFunc(nextTopics, func(x instructions.Topic) bool { return x.Slug == t.Slug }); i >= 0 {
				nextTopics[i] = t
			} else {
				nextTopics = append(nextTopics, t)
			}
		}
	}
	res.Instructions = diffByFn(curTopics, nextTopics, func(t instructions.Topic) string { return t.Slug },
		func(a, b instructions.Topic) bool {
			return bytes.Equal(instructions.Format(a), instructions.Format(b)) && a.Body == b.Body
		})

	// Learnings of the projects found, translated.
	s.learn.mu.Lock()
	curLearn := slices.Clone(s.learn.list)
	s.learn.mu.Unlock()
	affected := map[string]bool{} // local project ids (or pending bundle ids)
	var inLearn []protocol.Learning
	for _, l := range b.Learnings {
		lid, ok := idMap[l.ProjectID]
		if !ok {
			res.SkippedLearnings++
			continue
		}
		l.ProjectID = cmpOrPending(lid, l.ProjectID)
		l.Dropped = false
		// As a reviewer's would be: one bounded paragraph (each one is a
		// line of the learnings topic every session gets), an id.
		l.Text = cleanLearning(l.Text)
		if l.Proposed != "" {
			l.Proposed = cleanLearning(l.Proposed)
		}
		if l.ID == "" {
			l.ID = newID()
		}
		inLearn = append(inLearn, l)
		affected[l.ProjectID] = true
	}
	if mode == protocol.ConfigReplace {
		for _, m := range matches {
			if m.res.Status == protocol.ConfigProjectMatched {
				affected[m.local.ID] = true
			}
		}
	}
	nextLearn := slices.Clone(curLearn)
	if mode == protocol.ConfigReplace {
		nextLearn = slices.DeleteFunc(nextLearn, func(l protocol.Learning) bool { return affected[l.ProjectID] })
	}
	for _, l := range inLearn {
		k := learningKey(l.ProjectID, l.Text)
		if i := slices.IndexFunc(nextLearn, func(x protocol.Learning) bool { return learningKey(x.ProjectID, x.Text) == k }); i >= 0 {
			l.ID = nextLearn[i].ID
			nextLearn[i] = l
		} else {
			if slices.ContainsFunc(nextLearn, func(x protocol.Learning) bool { return x.ID == l.ID }) {
				l.ID = newID()
			}
			nextLearn = append(nextLearn, l)
		}
	}
	// Newest first, as the book keeps them, and at most learningKeep
	// per project.
	sort.SliceStable(nextLearn, func(i, j int) bool { return nextLearn[i].At.After(nextLearn[j].At) })
	nextLearn = trimLearnings(nextLearn)
	projName := func(localOrPending string) string {
		for bid, lid := range idMap {
			if cmpOrPending(lid, bid) == localOrPending {
				return names[bid]
			}
		}
		if pr, err := s.projects.Get(localOrPending); err == nil {
			return pr.Name
		}
		return localOrPending
	}
	res.Learnings = diffByFn(curLearn, nextLearn,
		func(l protocol.Learning) string { return learningKey(l.ProjectID, l.Text) },
		func(a, b protocol.Learning) bool {
			return a.State == b.State && a.Text == b.Text && a.Proposed == b.Proposed
		})
	for _, c := range []*[]string{&res.Learnings.Added, &res.Learnings.Changed, &res.Learnings.Removed} {
		for i, k := range *c {
			pid, text, _ := strings.Cut(k, "\x00")
			(*c)[i] = learningName(projName(pid), text)
		}
	}

	for _, m := range matches {
		res.Projects = append(res.Projects, m.res)
	}
	if p.DryRun {
		return res, nil
	}

	// Apply: back up, then projects first (added ones get their ids).
	backup, err := s.configBackup()
	if err != nil {
		return res, fmt.Errorf("backup: %w", err)
	}
	res.Backup = backup
	// Windows see the projects even when a later step fails.
	defer s.projectsChanged()
	var order []string
	for i, m := range matches {
		bp := b.Projects[i]
		lid := m.local.ID
		switch m.res.Status {
		case protocol.ConfigProjectMissing:
			continue
		case protocol.ConfigProjectAdded:
			added, err := s.projects.Add(m.local.Path, "")
			if err != nil {
				return res, fmt.Errorf("adding %s: %w", m.local.Path, err)
			}
			lid = added.ID
			res.Projects[i].LocalID = lid
			idMap[bp.ID] = lid
		}
		order = append(order, lid)
		if m.res.Status == protocol.ConfigProjectMatched && !res.Projects[i].Changed {
			continue
		}
		patch := projectPatch(bp)
		if _, err := s.projects.Update(lid, patch); err != nil {
			if code, _, _ := apierr.Code(err); code != apierr.ProjectNameTaken {
				return res, fmt.Errorf("project %s: %w", bp.Name, err)
			}
			// Another project here has the name: keep this one's.
			patch.Name = nil
			if _, err := s.projects.Update(lid, patch); err != nil {
				return res, fmt.Errorf("project %s: %w", bp.Name, err)
			}
		}
	}
	if len(order) > 0 {
		if _, err := s.projects.Reorder(order); err != nil {
			return res, err
		}
	}
	// Pending ids (projects just added) → their new ids.
	resolve := func(id string) string {
		if lid, ok := idMap[id]; ok && lid != "" {
			return lid
		}
		return id
	}

	if len(b.Settings) > 0 && len(res.Settings) > 0 {
		if err := settings.Save(s.cfg.Paths.Settings(), next); err != nil {
			return res, fmt.Errorf("settings: %w", err)
		}
		s.bus.publish(protocol.Event{Type: protocol.EventUsagePlans, At: time.Now().UTC()})
	}

	if len(res.Profiles.Added)+len(res.Profiles.Changed)+len(res.Profiles.Removed) > 0 {
		if _, err := s.profiles.Replace(nextProfiles); err != nil {
			return res, fmt.Errorf("profiles: %w", err)
		}
		s.detector.Rescan()
		s.bus.publish(protocol.Event{Type: protocol.EventProfiles, At: time.Now().UTC()})
	}

	store := s.instr()
	write := map[string]bool{}
	for _, slug := range append(slices.Clone(res.Instructions.Added), res.Instructions.Changed...) {
		write[slug] = true
	}
	for _, t := range nextTopics {
		if !write[t.Slug] {
			continue
		}
		for i, id := range t.Projects {
			t.Projects[i] = resolve(id)
		}
		if err := store.Put(t); err != nil {
			return res, fmt.Errorf("instructions: %s: %w", t.Slug, err)
		}
	}
	for _, slug := range res.Instructions.Removed {
		if err := store.Delete(slug); err != nil && !errors.Is(err, instructions.ErrNotFound) {
			return res, fmt.Errorf("instructions: %s: %w", slug, err)
		}
	}

	if len(res.Learnings.Added)+len(res.Learnings.Changed)+len(res.Learnings.Removed) > 0 {
		for i := range nextLearn {
			nextLearn[i].ProjectID = resolve(nextLearn[i].ProjectID)
		}
		s.learn.mu.Lock()
		s.learn.list = nextLearn
		err := s.learn.saveLocked()
		s.learn.mu.Unlock()
		if err != nil {
			return res, fmt.Errorf("learnings: %w", err)
		}
		for id := range affected {
			if proj, err := s.projects.Get(resolve(id)); err == nil {
				s.writeLearnings(proj)
				s.publishLearnings(proj.ID, false)
			}
		}
	}
	s.log.Info("config imported", "mode", mode, "settings", len(res.Settings), "profiles", res.Profiles,
		"instructions", res.Instructions, "learnings", res.Learnings, "backup", backup)
	return res, nil
}

// trimLearnings keeps at most learningKeep learnings per project
// (newest-first list): the oldest rejected ones go first, as in
// trimLearningsLocked.
func trimLearnings(list []protocol.Learning) []protocol.Learning {
	seen := map[string]bool{}
	for _, l := range slices.Clone(list) {
		if !seen[l.ProjectID] {
			seen[l.ProjectID] = true
			list = trimProjectLearnings(list, l.ProjectID)
		}
	}
	return list
}

func emptyChanges() protocol.ConfigChanges {
	return protocol.ConfigChanges{Added: []string{}, Changed: []string{}, Removed: []string{}}
}

// cmpOrPending is a project's local id, or its bundle id while it is
// still to be added.
func cmpOrPending(localID, bundleID string) string {
	if localID != "" {
		return localID
	}
	return bundleID
}

func diffBy[T any](cur, next []T, key func(T) string) protocol.ConfigChanges {
	return diffByFn(cur, next, key, func(a, b T) bool { return sameJSON(a, b) })
}

// diffByFn lists, by key, what next adds to cur, changes and removes.
func diffByFn[T any](cur, next []T, key func(T) string, same func(a, b T) bool) protocol.ConfigChanges {
	out := emptyChanges()
	was := make(map[string]T, len(cur))
	for _, x := range cur {
		was[key(x)] = x
	}
	now := map[string]bool{}
	for _, x := range next {
		k := key(x)
		now[k] = true
		if old, ok := was[k]; !ok {
			out.Added = append(out.Added, k)
		} else if !same(old, x) {
			out.Changed = append(out.Changed, k)
		}
	}
	for _, x := range cur {
		if k := key(x); !now[k] {
			out.Removed = append(out.Removed, k)
		}
	}
	return out
}

// configBackup copies the files an import may change to
// <config>/backups/import-<time>/ and returns that folder.
func (s *Server) configBackup() (string, error) {
	dir := filepath.Join(s.cfg.Paths.ConfigDir, "backups", "import-"+time.Now().UTC().Format("20060102-150405.000"))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	for _, f := range []string{s.cfg.Paths.Settings(), s.cfg.Paths.Profiles(), s.cfg.Paths.Projects(), s.cfg.Paths.Learnings()} {
		if err := copyFile(f, filepath.Join(dir, filepath.Base(f))); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	src := s.instr().Dir()
	ents, err := os.ReadDir(src)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if len(ents) > 0 {
		if err := os.MkdirAll(filepath.Join(dir, "instructions"), 0o700); err != nil {
			return "", err
		}
	}
	for _, e := range ents {
		if e.Type().IsRegular() {
			if err := copyFile(filepath.Join(src, e.Name()), filepath.Join(dir, "instructions", e.Name())); err != nil {
				return "", err
			}
		}
	}
	return dir, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
