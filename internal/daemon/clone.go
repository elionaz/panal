package daemon

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
)

// cloneTO bounds a clone (a stalled transfer fails sooner: gitx.Clone).
var cloneTO = 10 * time.Minute

// projectClone clones p.Repo into p.Dir/<its name> and adds the clone as
// a project. A failed clone leaves nothing behind (git removes it).
func (s *Server) projectClone(p protocol.ProjectCloneParams) (project.Project, error) {
	url, name, err := gitx.CloneURL(p.Repo)
	if err != nil {
		return project.Project{}, err
	}
	if !filepath.IsAbs(p.Dir) {
		return project.Project{}, fmt.Errorf("say where to put the repository (an absolute folder), not %q", p.Dir)
	}
	dest := filepath.Join(filepath.Clean(p.Dir), name)
	ctx, cancel := context.WithTimeout(s.bg, cloneTO)
	defer cancel()
	s.log.Info("cloning", "repo", url, "into", dest)
	if err := gitx.Clone(ctx, url, dest); err != nil {
		return project.Project{}, err
	}
	proj, err := s.projects.Add(dest, p.Name)
	if err != nil {
		return project.Project{}, fmt.Errorf("cloned into %s, but adding it as a project failed: %w", dest, err)
	}
	s.projectsChanged()
	return proj, nil
}

// createTO bounds making a new project (gh's push included).
var createTO = 2 * time.Minute

// projectCreate makes p.Dir/p.Name a new repository and adds it as a
// project; asked, it also creates the GitHub repository. A GitHub failure
// leaves the local project (GitHubError says why).
func (s *Server) projectCreate(p protocol.ProjectCreateParams) (protocol.ProjectCreateResult, error) {
	name, err := gitx.FolderName(p.Name)
	if err != nil {
		return protocol.ProjectCreateResult{}, err
	}
	if !filepath.IsAbs(p.Dir) {
		return protocol.ProjectCreateResult{}, fmt.Errorf("say where to make the project (an absolute folder), not %q", p.Dir)
	}
	dir := filepath.Join(filepath.Clean(p.Dir), name)
	ctx, cancel := context.WithTimeout(s.bg, createTO)
	defer cancel()
	if err := gitx.Init(ctx, dir, name); err != nil {
		return protocol.ProjectCreateResult{}, err
	}
	proj, err := s.projects.Add(dir, "")
	if err != nil {
		return protocol.ProjectCreateResult{}, fmt.Errorf("made %s, but adding it as a project failed: %w", dir, err)
	}
	s.projectsChanged()
	s.log.Info("project created", "dir", dir, "github", p.GitHub)
	out := protocol.ProjectCreateResult{Project: proj}
	if p.GitHub {
		url, err := forge.CreateGitHubRepo(ctx, dir, s.cfg.SearchPath(), name, !p.Public)
		if err != nil {
			s.log.Warn("github repository not created", "dir", dir, "err", err)
			out.GitHubError = err.Error()
		}
		out.GitHubURL = url
	}
	return out, nil
}
