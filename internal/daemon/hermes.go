package daemon

import (
	"github.com/elionaz/panal/internal/hooks"
	"github.com/elionaz/panal/internal/protocol"
)

// hermes connects or disconnects Hermes' hooks (method), or only reports
// them. The hook command runs this daemon's executable, as every other
// integration's does.
func (s *Server) hermes(method string) (protocol.HermesStatus, error) {
	path := hooks.HermesConfigPath()
	var err error
	switch method {
	case protocol.MethodHermesConnect:
		err = hooks.ConnectHermes(path, s.cfg.Exe)
	case protocol.MethodHermesDisconnect:
		err = hooks.DisconnectHermes(path)
	}
	if err != nil {
		return protocol.HermesStatus{}, err
	}
	st, err := hooks.HermesStatus(path, s.cfg.Exe)
	if err != nil {
		return protocol.HermesStatus{}, err
	}
	if method != protocol.MethodHermesStatus {
		s.log.Info("hermes hooks", "method", method, "config", path, "connected", st.Connected)
	}
	return protocol.HermesStatus{ConfigPath: path, Connected: st.Connected, Current: st.Current}, nil
}
