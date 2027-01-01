package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/atomicfile"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/instructions"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
)

// Learnings (learning.*): lessons a reviewer proposes for every agent of
// a project (`panal review submit --learning`). Depending on the project
// (project.Review.Learnings) they wait for the user (approve), are kept
// at once (auto) or are not asked for (off). The accepted ones make up
// an instructions topic of the project, learnings-<project id>, which
// every new session of the project receives like the user's own topics;
// live sessions are not interrupted (a message would wake them all).

const (
	// learningKeep bounds the learnings kept per project.
	learningKeep = 200
	// learningTextMax bounds one learning's text.
	learningTextMax = 500
	// learningTopicMax bounds the topic's text: it goes into every
	// session's context, so the newest learnings that fit are kept.
	learningTopicMax = 6 << 10
)

type learnBook struct {
	mu   sync.Mutex // a leaf lock
	path string
	list []protocol.Learning // newest first
}

func loadLearnings(path string) *learnBook {
	b := &learnBook{path: path}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &b.list)
	}
	return b
}

func (b *learnBook) saveLocked() error {
	data, err := json.MarshalIndent(b.list, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Replace(b.path, data, 0o600)
}

// learningSlug is the instructions topic of a project's learnings.
func learningSlug(projectID string) string { return "learnings-" + projectID }

// normLearning is a learning's text for comparisons.
func normLearning(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// cleanLearning trims a learning's text to one bounded paragraph.
func cleanLearning(s string) string {
	return truncRunes(strings.Join(strings.Fields(s), " "), learningTextMax)
}

// reviewLearnings records the learnings of review r as the project says.
func (s *Server) reviewLearnings(proj project.Project, r reviewRec) {
	s.addLearnings(proj, r.Learnings, protocol.Learning{Number: r.Number, ReviewID: r.ID})
}

// addLearnings proposes texts for proj's agents, like tmpl (where they
// came from: a review, or a role's run when tmpl.Role is set).
func (s *Server) addLearnings(proj project.Project, texts []string, tmpl protocol.Learning) {
	mode := s.reviewConfig(proj).Learnings
	if mode == project.LearningsOff || len(texts) == 0 {
		return
	}
	now := time.Now().UTC()
	var added int
	s.learn.mu.Lock()
	for _, text := range texts {
		text = cleanLearning(text)
		if text == "" {
			continue
		}
		// Proposed before (even rejected: the user said no): not again.
		if slices.ContainsFunc(s.learn.list, func(l protocol.Learning) bool {
			return l.ProjectID == proj.ID && (normLearning(l.Text) == normLearning(text) || normLearning(l.Proposed) == normLearning(text))
		}) {
			continue
		}
		l := tmpl
		l.ID, l.ProjectID, l.Text, l.State, l.At = newID(), proj.ID, text, protocol.LearningPending, now
		if mode == project.LearningsAuto {
			l.State, l.DecidedAt = protocol.LearningAccepted, now
		}
		s.learn.list = slices.Insert(s.learn.list, 0, l)
		added++
	}
	s.trimLearningsLocked(proj.ID)
	err := s.learn.saveLocked()
	s.learn.mu.Unlock()
	if err != nil {
		s.log.Warn("learnings.json", "err", err)
	}
	if added == 0 {
		return
	}
	s.log.Info("learnings proposed", "project", proj.Name, "review", tmpl.ReviewID, "role", tmpl.Role, "n", added, "mode", mode)
	switch {
	case mode == project.LearningsAuto && tmpl.Role != "":
		s.writeLearnings(proj)
		s.reviewNotify(proj, i18n.RoleLearningNotifyAuto, added, tmpl.Role)
	case mode == project.LearningsAuto:
		s.writeLearnings(proj)
		s.reviewNotify(proj, i18n.LearningNotifyAuto, added)
	case tmpl.Role != "":
		s.reviewNotify(proj, i18n.RoleLearningNotifyPending, tmpl.Role, added)
	default:
		s.reviewNotify(proj, i18n.LearningNotifyPending, added)
	}
	s.publishLearnings(proj.ID, mode != project.LearningsAuto)
}

// trimLearningsLocked keeps the newest learningKeep of projectID (the
// pending and accepted ones before the rejected). s.learn.mu held.
func (s *Server) trimLearningsLocked(projectID string) {
	s.learn.list = trimProjectLearnings(s.learn.list, projectID)
}

// trimProjectLearnings keeps at most learningKeep of projectID's
// learnings in list (newest first): the oldest rejected ones go first.
func trimProjectLearnings(list []protocol.Learning, projectID string) []protocol.Learning {
	n := 0
	for _, l := range list {
		if l.ProjectID == projectID {
			n++
		}
	}
	for i := len(list) - 1; i >= 0 && n > learningKeep; i-- {
		if l := list[i]; l.ProjectID == projectID && l.State == protocol.LearningRejected {
			list = slices.Delete(list, i, i+1)
			n--
		}
	}
	for i := len(list) - 1; i >= 0 && n > learningKeep; i-- {
		if list[i].ProjectID == projectID {
			list = slices.Delete(list, i, i+1)
			n--
		}
	}
	return list
}

func (s *Server) publishLearnings(projectID string, raised bool) {
	s.bus.publish(protocol.Event{Type: protocol.EventLearnings, ProjectID: projectID, Raised: raised, At: time.Now().UTC()})
}

func (s *Server) learningList(p protocol.LearningListParams) ([]protocol.Learning, error) {
	if p.ProjectID != "" {
		proj, err := s.projects.Get(p.ProjectID)
		if err != nil {
			return nil, err
		}
		p.ProjectID = proj.ID
	}
	s.learn.mu.Lock()
	defer s.learn.mu.Unlock()
	out := []protocol.Learning{}
	for _, l := range s.learn.list {
		if (p.ProjectID == "" || l.ProjectID == p.ProjectID) && (p.State == "" || l.State == p.State) {
			out = append(out, l)
		}
	}
	return out, nil
}

func (s *Server) learningDecide(p protocol.LearningDecideParams) (protocol.Learning, error) {
	text := cleanLearning(p.Text)
	s.learn.mu.Lock()
	i := slices.IndexFunc(s.learn.list, func(l protocol.Learning) bool { return l.ID == p.ID })
	if i < 0 {
		s.learn.mu.Unlock()
		return protocol.Learning{}, fmt.Errorf("no learning %q", p.ID)
	}
	l := s.learn.list[i]
	wasAccepted := l.State == protocol.LearningAccepted
	switch {
	case p.Remove:
		s.learn.list = slices.Delete(s.learn.list, i, i+1)
	case p.Accept:
		if strings.TrimSpace(p.Text) != "" && text != l.Text {
			if l.Proposed == "" {
				l.Proposed = l.Text
			}
			l.Text = text
		}
		l.State, l.DecidedAt = protocol.LearningAccepted, time.Now().UTC()
		s.learn.list[i] = l
	default:
		l.State, l.DecidedAt = protocol.LearningRejected, time.Now().UTC()
		s.learn.list[i] = l
	}
	err := s.learn.saveLocked()
	s.learn.mu.Unlock()
	if err != nil {
		return l, err
	}
	s.log.Info("learning decided", "id", l.ID, "accept", p.Accept, "remove", p.Remove)
	if wasAccepted || p.Accept {
		if proj, err := s.projects.Get(l.ProjectID); err == nil {
			s.writeLearnings(proj)
		}
	}
	s.publishLearnings(l.ProjectID, false)
	return l, nil
}

// writeLearnings rewrites proj's learnings topic from its accepted
// learnings: the newest that fit, oldest first; none removes it. The
// user's choices on the topic (enabled, order) stay.
func (s *Server) writeLearnings(proj project.Project) {
	slug := learningSlug(proj.ID)
	s.learn.mu.Lock()
	var lines []string
	size := 0
	for i := range s.learn.list {
		l := &s.learn.list[i]
		if l.ProjectID != proj.ID || l.State != protocol.LearningAccepted {
			continue
		}
		line := "- " + l.Text + "\n"
		l.Dropped = size+len(line) > learningTopicMax
		if !l.Dropped {
			size += len(line)
			lines = append(lines, line)
		}
	}
	err := s.learn.saveLocked()
	s.learn.mu.Unlock()
	if err != nil {
		s.log.Warn("learnings.json", "err", err)
	}
	store := s.instr()
	if len(lines) == 0 {
		if err := store.Delete(slug); err != nil && !errors.Is(err, instructions.ErrNotFound) {
			s.log.Warn("learnings topic", "project", proj.Name, "err", err)
		}
		return
	}
	slices.Reverse(lines) // oldest first
	l := s.lang()
	t := instructions.Topic{Slug: slug, Title: fitBytes(i18n.T(l, i18n.LearningTopicTitle, proj.Name), 80),
		Description: i18n.T(l, i18n.LearningTopicDescription), Load: instructions.LoadAlways,
		Projects: []string{proj.ID}, Enabled: true, Order: 1000,
		Body: i18n.T(l, i18n.LearningTopicIntro) + "\n\n" + strings.Join(lines, "")}
	if old, err := store.Get(slug); err == nil {
		t.Enabled, t.Order = old.Enabled, old.Order
	}
	if err := store.Put(t); err != nil {
		s.log.Warn("learnings topic", "project", proj.Name, "err", err)
	}
}

// fitBytes cuts s (at a rune) to at most n bytes.
func fitBytes(s string, n int) string {
	for len(s) > n {
		r := []rune(s)
		s = string(r[:len(r)-1])
	}
	return s
}
