package daemon

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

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
