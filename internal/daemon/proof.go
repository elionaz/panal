package daemon

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/session"
)

// A session's proof (PANAL_SESSION_PROOF) is an HMAC of its id under a
// key only the daemon reads. A process the daemon cannot place in the
// session's process tree proves with it that the session started it: the
// tools Hermes Agent runs in its gateway, shared by all its sessions,
// which gets the proof from the session's terminal through
// terminal.client_env_passthrough. The key lasts across restarts, so a
// proof Hermes froze with its session stays valid.

const sessionKeyLen = 32

// loadSessionKey reads the key at path, creating it the first time.
func loadSessionKey(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil && len(b) == sessionKeyLen {
		return b, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, sessionKeyLen)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, key, 0o600); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return nil, fmt.Errorf("session key: %w", err)
	}
	return key, nil
}

// sessionProof is the proof session id's processes get.
func (s *Server) sessionProof(id string) string {
	if len(s.sessionKey) == 0 {
		return ""
	}
	m := hmac.New(sha256.New, s.sessionKey)
	m.Write([]byte("panal session proof\x00" + id))
	return hex.EncodeToString(m.Sum(nil))
}

// provenSession is the live session req proves it comes from, nil for none.
func (s *Server) provenSession(req protocol.Request) *session.Session {
	if req.Session == "" || req.Proof == "" {
		return nil
	}
	want := s.sessionProof(req.Session)
	if want == "" || !hmac.Equal([]byte(want), []byte(req.Proof)) {
		return nil
	}
	sess, err := s.lookup(req.Session)
	if err != nil || sess.Suspended() {
		return nil
	}
	if _, exited := sess.ExitCode(); exited {
		return nil
	}
	return sess
}
