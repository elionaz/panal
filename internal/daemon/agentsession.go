package daemon

import (
	"encoding/json"
	"net"
	"path/filepath"

	"github.com/elionaz/panal/internal/profile"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/session"
)

// routeNotify fills in the session of a session.notify sent without one
// (Hermes' hooks: see hooks/hermessession.go). ok is false when no
// session matches: the notify is dropped.
func (s *Server) routeNotify(conn net.Conn, req *protocol.Request) (ok bool) {
	var p protocol.NotifyParams
	if json.Unmarshal(req.Params, &p) != nil || p.SessionID != "" {
		return true // dispatch reports bad params as usual
	}
	sess := s.agentSession(conn, *req, p.Agent, p.AgentSessionID, p.AgentCwd)
	if sess == nil {
		return false
	}
	p.SessionID = sess.ID
	b, err := json.Marshal(p)
	if err != nil {
		return false
	}
	req.Params = b
	return true
}

// agentSession is the live panal session running agent's session ref:
// the one that last reported ref, else the only one in cwd (preferring
// those that have reported no ref yet), else the one the caller runs in.
// The caller comes last: a gateway one session started can run the hooks
// of all of them.
func (s *Server) agentSession(conn net.Conn, req protocol.Request, agent, ref, cwd string) *session.Session {
	if agent == "" || ref == "" {
		return nil
	}
	ps, err := profile.Load(s.cfg.Paths.Profiles(), nil)
	if err != nil {
		return nil
	}
	runs := func(sess *session.Session) bool {
		prof, ok := profile.Find(ps, sess.ProfileID)
		return ok && prof.SetupHooks == agent
	}
	var live []*session.Session
	for _, sess := range s.liveSessions() {
		if runs(sess) {
			live = append(live, sess)
		}
	}
	refOf := func(sess *session.Session) string {
		if rec, ok := s.store.Get(sess.ID); ok && rec.Resume != nil && rec.Resume.Agent == agent {
			return rec.Resume.SessionID
		}
		return ""
	}
	for _, sess := range live {
		if refOf(sess) == ref {
			return sess
		}
	}
	if cwd != "" {
		var in, fresh []*session.Session
		for _, sess := range live {
			if sameDir(sess.Cwd, cwd) {
				in = append(in, sess)
				if refOf(sess) == "" {
					fresh = append(fresh, sess)
				}
			}
		}
		switch {
		case len(in) == 1:
			return in[0]
		case len(fresh) == 1:
			return fresh[0]
		case len(in) > 1:
			return nil // ambiguous: better nothing than the wrong session
		}
	}
	if caller := s.callerSession(conn, req); caller != nil && runs(caller) {
		return caller
	}
	return nil
}

// sameDir reports whether a and b name the same folder.
func sameDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if a == b {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}
