package daemon

import (
	"slices"
	"time"

	"github.com/elionaz/panal/internal/protocol"
)

// Suggested commands: the shell blocks of an agent's last message, which
// its end-of-turn hook reports (hooks.Commands). The app offers to paste
// them into a shell session; panal never runs them. They live only in
// memory: a new turn, the session's exit or a daemon restart drops them.

func (s *Server) sessionCommands(id string) []string {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	return slices.Clone(s.suggest[id])
}

// Suggestion limits (what hooks.ShellBlocks applies, for any client).
const (
	maxCommands     = 5
	maxCommandBytes = 4 << 10
)

// setCommands records session id's suggestions (nil clears them) and
// tells the clients when they changed.
func (s *Server) setCommands(id string, cmds []string) {
	var keep []string
	for _, c := range cmds {
		if c != "" && len(c) <= maxCommandBytes && len(keep) < maxCommands {
			keep = append(keep, c)
		}
	}
	cmds = keep
	s.namesMu.Lock()
	if slices.Equal(s.suggest[id], cmds) {
		s.namesMu.Unlock()
		return
	}
	if len(cmds) == 0 {
		delete(s.suggest, id)
	} else {
		s.suggest[id] = slices.Clone(cmds)
	}
	s.namesMu.Unlock()
	s.bus.publish(protocol.Event{Type: protocol.EventSessionCommands, SessionID: id, At: time.Now().UTC(), Commands: slices.Clone(cmds)})
}

func (s *Server) forgetCommands(id string) {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	delete(s.suggest, id)
}
