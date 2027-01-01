package daemon

import (
	"context"
	"fmt"
	"net"
	"strconv"

	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/repoconfig"
)

// Ports per session, so two agents starting dev servers don't both want
// 3000. Every session gets PANAL_PORT; when the repository's .panal.yaml
// asks for ports, each one it names (web, api…) is a port of its own, set
// in its variables (WEB_PORT…, or PORT for the short form) and shown by
// the UIs; PANAL_PORT is the first of them. Each port is the lowest one
// from its base (3000 when the project asked for none) that no other live
// session of the project holds and nothing listens on; a session keeps
// its ports when it is resumed.

const (
	defaultPortBase = 3000
	portRange       = 100 // ports tried from a base
)

// sessPort is one of a session's ports: its name ("" for the short form
// or when the project asked for none) and the variables set to it besides
// PANAL_PORT (none: the project did not ask for ports).
type sessPort struct {
	Name string
	Port int
	Env  []string
}

// sessPorts are a session's ports; the first is PANAL_PORT.
type sessPorts []sessPort

// primary is the session's first port (zero when it has none).
func (ps sessPorts) primary() sessPort {
	if len(ps) == 0 {
		return sessPort{}
	}
	return ps[0]
}

// asked reports whether the project asked for these ports (so the UIs
// show them).
func (ps sessPorts) asked() bool { return len(ps.primary().Env) > 0 }

func (s *Server) sessionPorts(id string) sessPorts {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	return s.ports[id]
}

func (s *Server) setPorts(id string, ps sessPorts) {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	if len(ps) == 0 {
		delete(s.ports, id)
		return
	}
	s.ports[id] = ps
}

func (s *Server) forgetPort(id string) { s.setPorts(id, nil) }

// portEnv is the environment a session gets for ps.
func portEnv(ps sessPorts) []string {
	if len(ps) == 0 {
		return nil
	}
	env := []string{"PANAL_PORT=" + strconv.Itoa(ps[0].Port)}
	for _, p := range ps {
		v := strconv.Itoa(p.Port)
		for _, name := range p.Env {
			env = append(env, name+"="+v)
		}
	}
	return env
}

// portInfo is ps as the UIs see it (nil when the project did not ask).
func portInfo(ps sessPorts) []protocol.PortInfo {
	if !ps.asked() {
		return nil
	}
	out := make([]protocol.PortInfo, 0, len(ps))
	for _, p := range ps {
		out = append(out, protocol.PortInfo{Name: p.Name, Port: p.Port, Env: p.Env})
	}
	return out
}

// portFree reports whether nothing listens on port (any interface).
var portFree = func(port int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

// assignPorts picks session id's ports in project projectID (see above).
// A port that finds no free one in its range is left out (logged); when
// the first one is, the session gets none.
func (s *Server) assignPorts(projectID, id string, cfg []repoconfig.Port) sessPorts {
	if len(cfg) == 0 {
		cfg = []repoconfig.Port{{Base: defaultPortBase}}
	}
	taken := map[int]bool{}
	s.mu.Lock()
	var others []string
	for oid, sess := range s.sessions {
		if oid != id && sess.ProjectID == projectID {
			others = append(others, oid)
		}
	}
	s.mu.Unlock()
	for _, oid := range others {
		for _, p := range s.sessionPorts(oid) {
			taken[p.Port] = true
		}
	}
	var out sessPorts
	for i, c := range cfg {
		port := 0
		for try := c.Base; try < c.Base+portRange && try <= 65535; try++ {
			if !taken[try] && portFree(try) {
				port = try
				break
			}
		}
		if port == 0 {
			s.log.Warn("no free port", "session", id, "name", c.Name, "base", c.Base, "range", portRange)
			if i == 0 {
				return nil
			}
			continue
		}
		taken[port] = true
		out = append(out, sessPort{Name: c.Name, Port: port, Env: c.Env})
	}
	return out
}

// repoConfig reads the .panal.yaml of proj's repository (zero when it
// is not a repository, has none, or the file is invalid: logged).
func (s *Server) repoConfig(proj project.Project) repoconfig.Config {
	ctx, cancel := context.WithTimeout(s.bg, gitQueryTO)
	defer cancel()
	if !gitx.IsRepo(ctx, proj.Path) {
		return repoconfig.Config{}
	}
	top, err := gitx.RepoRoot(ctx, proj.Path)
	if err != nil {
		return repoconfig.Config{}
	}
	repo, err := gitx.MainWorktree(ctx, top)
	if err != nil {
		return repoconfig.Config{}
	}
	cfg, err := repoconfig.Load(repo)
	if err != nil {
		s.log.Warn("repository config", "project", proj.Name, "err", err)
		return repoconfig.Config{}
	}
	return cfg
}
