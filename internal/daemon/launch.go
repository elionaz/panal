package daemon

import (
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/peercred"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/settings"
)

// Outside bots. An assistant that runs commands on the user's Mac (Grok
// Bot's local tools) can drive panal through its CLI: list the projects,
// agents and sessions, read their output and changes, and ask for a new
// session with a task. Who calls is read from the caller's process tree
// (a descendant of the bot's app), so it is a guard against a bot doing
// more than it was asked, not a security boundary: anything running as
// the user can reach the socket. What such a caller may do:
//
//   - read (botMethods), as any client;
//   - session.spawn, which waits for the user to approve it in the app
//     (launch.list, launch.decide) or with panal launch approve; in a
//     project the user set to approve bots (project.AutoApproveBots) a
//     launch in a new worktree starts at once, up to maxAutoBotSessions
//     of the bots' sessions running there, and the user is told;
//   - nothing else: closing sessions, worktrees, pull requests, settings
//     and messages stay the user's.

// launchWait is how long a bot's launch waits for the user.
var launchWait = 10 * time.Minute

// maxAutoBotSessions is how many sessions bots started may run in a
// project before its auto-approval asks the user again.
var maxAutoBotSessions = 3

// launchAuto marks (Event.AttentionKind) a launch.changed event for a
// launch that started without asking: the user is told, not asked.
const launchAuto = "auto"

// botMethods are open to outside bots: they only read.
var botMethods = map[string]bool{
	protocol.MethodDaemonPing:         true,
	protocol.MethodProjectList:        true,
	protocol.MethodProjectGit:         true,
	protocol.MethodSessionList:        true,
	protocol.MethodSessionTail:        true,
	protocol.MethodSessionDiff:        true,
	protocol.MethodProfileList:        true,
	protocol.MethodProfileCatalog:     true,
	protocol.MethodSettingsGet:        true,
	protocol.MethodEventsSubscribe:    true,
	protocol.MethodWorktreeList:       true,
	protocol.MethodWorktreeDiff:       true,
	protocol.MethodHistorySearch:      true,
	protocol.MethodHistoryGet:         true,
	protocol.MethodForgeStatus:        true,
	protocol.MethodForgeList:          true,
	protocol.MethodForgeComments:      true,
	protocol.MethodInstructionsList:   true,
	protocol.MethodInstructionsShow:   true,
	protocol.MethodMsgPeers:           true,
	protocol.MethodMsgList:            true,
	protocol.MethodBrowserStatus:      true,
	protocol.MethodHermesStatus:       true,
	protocol.MethodSessionHandoffNote: true,
}

// originName is how the user knows the bot.
func originName(origin string) string { return protocol.OriginName(origin) }

// originFromComm is the bot a process name belongs to ("" none): Grok
// Bot's app and its helpers ("Grok Bot", "Grok Bot Helper").
func originFromComm(comm string) string {
	c := strings.ToLower(strings.NewReplacer("-", " ", "_", " ").Replace(strings.TrimSpace(comm)))
	if strings.HasPrefix(c, "grok bot") || c == "grokbot" {
		return protocol.OriginGrokBot
	}
	return ""
}

// connOrigin is the bot conn's peer runs under, "" for none (the user,
// the app, a panal session).
func (s *Server) connOrigin(conn net.Conn) string {
	if s.cfg.OriginOf != nil {
		return s.cfg.OriginOf(conn)
	}
	pid, err := peercred.PeerPID(conn)
	if err != nil || pid <= 1 {
		return ""
	}
	self := os.Getpid()
	for i, p := 0, pid; i < maxAncestors && p > 1; i++ {
		// Under the daemon: a panal session (even if a bot started the
		// daemon, its sessions are panal's).
		if p == self {
			return ""
		}
		ppid, comm, err := peercred.ParentComm(p)
		if err != nil {
			return ""
		}
		if o := originFromComm(comm); o != "" {
			return o
		}
		p = ppid
	}
	return ""
}

// botRequest serves req (not in botMethods) from an outside bot: spawn
// waits for the user, the rest is refused.
func (s *Server) botRequest(origin string, req protocol.Request) (any, error) {
	if req.Method == protocol.MethodSessionSpawn {
		p, err := decode[protocol.SpawnParams](req.Params)
		if err != nil {
			return nil, err
		}
		return s.botSpawn(origin, p)
	}
	s.log.Warn("request from an outside bot refused", "origin", origin, "method", req.Method)
	return nil, apierr.New(apierr.BotForbidden, map[string]any{"origin": origin, "method": req.Method},
		"%s may only read panal and ask to start sessions (the user approves them); %s is the user's to do", originName(origin), req.Method)
}

// pendingLaunch is a bot's launch waiting for the user.
type pendingLaunch struct {
	req    protocol.LaunchRequest
	params protocol.SpawnParams
	answer chan bool // buffered: decide never blocks
}

type launchState struct {
	mu      sync.Mutex
	pending map[string]*pendingLaunch
	// auto serializes auto-approved launches, so two cannot both see room
	// for one more session.
	auto sync.Mutex
}

// botSpawn asks the user to approve p and starts it once they do.
func (s *Server) botSpawn(origin string, p protocol.SpawnParams) (protocol.SessionInfo, error) {
	proj, err := s.projects.Get(p.ProjectID)
	if err != nil {
		return protocol.SessionInfo{}, err
	}
	lp, err := s.resolveLaunch(p.ProfileID)
	if err != nil {
		return protocol.SessionInfo{}, err
	}
	if lp.prof.ID == "shell" || shells[lastPathElem(lp.cmd)] {
		return protocol.SessionInfo{}, apierr.New(apierr.BotForbidden, map[string]any{"origin": origin, "method": protocol.MethodSessionSpawn},
			"%s may start agents, not shells", originName(origin))
	}
	if strings.TrimSpace(p.Prompt) == "" {
		return protocol.SessionInfo{}, fmt.Errorf("say what the agent should do (--prompt)")
	}
	if len(p.Prompt) > 2*handoffNoteMax {
		return protocol.SessionInfo{}, fmt.Errorf("the task is %d bytes, the limit is %d", len(p.Prompt), 2*handoffNoteMax)
	}
	// Trusting a repository's setup command is the user's call.
	p.TrustSetup = false
	p.ProjectID = proj.ID
	if proj.AutoApproveBots && p.Mode == protocol.ModeWorktree && p.WorktreeID == "" {
		if info, ok, err := s.autoLaunch(origin, proj.Name, cmpOr(lp.prof.Name, lp.prof.ID), p); ok {
			return info, err
		}
	}

	now := time.Now().UTC()
	s.launches.mu.Lock()
	if s.launches.pending == nil {
		s.launches.pending = make(map[string]*pendingLaunch)
	}
	id := newID()
	for s.launches.pending[id] != nil {
		id = newID()
	}
	pl := &pendingLaunch{
		req: protocol.LaunchRequest{ID: id, Origin: origin, ProjectID: proj.ID, ProjectName: proj.Name,
			ProfileID: lp.prof.ID, ProfileName: cmpOr(lp.prof.Name, lp.prof.ID), Mode: p.Mode, Branch: p.Branch,
			WorktreeID: p.WorktreeID, Prompt: strings.TrimSpace(p.Prompt), At: now, Expires: now.Add(launchWait)},
		params: p,
		answer: make(chan bool, 1),
	}
	s.launches.pending[id] = pl
	s.launches.mu.Unlock()
	s.log.Info("launch asked", "id", id, "origin", origin, "project", proj.Name, "profile", lp.prof.ID, "mode", p.Mode)
	s.bus.publish(protocol.Event{Type: protocol.EventLaunch, SessionID: id, ProjectID: proj.ID, ProjectName: proj.Name,
		ProfileID: lp.prof.ID, SessionName: pl.req.ProfileName, Source: origin, Raised: true, At: now})
	if s.bus.uiCount() == 0 {
		go s.notifyLaunch(pl.req, false)
	}

	timer := time.NewTimer(launchWait)
	defer timer.Stop()
	var approve, answered bool
	select {
	case approve = <-pl.answer:
		answered = true
	case <-timer.C:
	case <-s.stop:
	}
	s.launches.mu.Lock()
	delete(s.launches.pending, id)
	s.launches.mu.Unlock()
	s.bus.publish(protocol.Event{Type: protocol.EventLaunch, SessionID: id, ProjectID: proj.ID, At: time.Now().UTC()})
	data := map[string]any{"origin": origin, "id": id}
	switch {
	case !answered:
		s.log.Info("launch expired", "id", id, "origin", origin)
		return protocol.SessionInfo{}, apierr.New(apierr.LaunchExpired, data,
			"nobody approved it in panal within %s: ask the user to open panal", launchWait)
	case !approve:
		s.log.Info("launch rejected", "id", id, "origin", origin)
		return protocol.SessionInfo{}, apierr.New(apierr.LaunchRejected, data, "the user did not approve starting %s in %s", pl.req.ProfileName, proj.Name)
	}
	s.log.Info("launch approved", "id", id, "origin", origin)
	return s.spawnWith(p, spawnExtra{origin: origin})
}

// autoLaunch starts p for origin without asking, in a project set to
// approve bots; ok is false when the project's bots already run
// maxAutoBotSessions sessions (the user is asked then).
func (s *Server) autoLaunch(origin, projectName, agent string, p protocol.SpawnParams) (protocol.SessionInfo, bool, error) {
	s.launches.auto.Lock()
	defer s.launches.auto.Unlock()
	if n := s.botSessions(p.ProjectID); n >= maxAutoBotSessions {
		s.log.Info("launch not auto-approved: the project's bots run enough sessions", "origin", origin, "project", projectName, "running", n)
		return protocol.SessionInfo{}, false, nil
	}
	info, err := s.spawnWith(p, spawnExtra{origin: origin})
	if err != nil {
		return info, true, err
	}
	s.log.Info("launch auto-approved", "session", info.ID, "origin", origin, "project", projectName, "profile", p.ProfileID)
	now := time.Now().UTC()
	s.bus.publish(protocol.Event{Type: protocol.EventLaunch, SessionID: info.ID, ProjectID: p.ProjectID, ProjectName: projectName,
		ProfileID: p.ProfileID, SessionName: agent, Source: origin, Raised: true, AttentionKind: launchAuto, At: now})
	if s.bus.uiCount() == 0 {
		go s.notifyLaunch(protocol.LaunchRequest{Origin: origin, ProjectName: projectName, ProfileName: agent}, true)
	}
	return info, true, nil
}

// botSessions is how many sessions bots started run in project.
func (s *Server) botSessions(projectID string) int {
	s.mu.Lock()
	var ids []string
	for id, sess := range s.sessions {
		if sess.ProjectID == projectID && sess.Alive() {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	n := 0
	for _, id := range ids {
		if o := s.sessionOrigin(id); o != "" && o != protocol.OriginReviewer {
			n++
		}
	}
	return n
}

func lastPathElem(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// launchList is what waits for the user, oldest first.
func (s *Server) launchList() protocol.LaunchList {
	s.launches.mu.Lock()
	out := make([]protocol.LaunchRequest, 0, len(s.launches.pending))
	for _, pl := range s.launches.pending {
		out = append(out, pl.req)
	}
	s.launches.mu.Unlock()
	slices.SortFunc(out, func(a, b protocol.LaunchRequest) int { return a.At.Compare(b.At) })
	return protocol.LaunchList{Launches: out}
}

// launchDecide answers a pending launch (the user: the app or the CLI).
func (s *Server) launchDecide(p protocol.LaunchDecideParams) (protocol.LaunchList, error) {
	s.launches.mu.Lock()
	pl := s.launches.pending[p.ID]
	if pl != nil {
		delete(s.launches.pending, p.ID) // answered once
	}
	s.launches.mu.Unlock()
	if pl == nil {
		return protocol.LaunchList{}, fmt.Errorf("no launch %q waits for an answer (it may have expired)", p.ID)
	}
	pl.answer <- p.Approve
	return s.launchList(), nil
}

// notifyLaunch tells the user (no app open) that a bot waits for them,
// or (auto) that it started a session without asking.
func (s *Server) notifyLaunch(r protocol.LaunchRequest, auto bool) {
	st, err := settings.Load(s.cfg.Paths.Settings())
	if err != nil {
		s.log.Warn("settings", "err", err)
	}
	if !st.Notify.ShouldNotify("launch") {
		return
	}
	key := i18n.NotifyLaunch
	if auto {
		key = i18n.NotifyLaunchAuto
	}
	s.cfg.Notifier(Notification{
		Title:     "panal",
		Body:      i18n.T(st.UI.Lang(), key, originName(r.Origin), r.ProfileName, r.ProjectName),
		Sound:     st.Notify.WantsSound("launch"),
		Kind:      "launch",
		Osascript: st.Notify.UsesOsascript(),
	})
}

// Origins of the sessions bots started (kept in sessions.json).

func (s *Server) setOrigin(id, origin string) {
	s.namesMu.Lock()
	s.origins[id] = origin
	s.namesMu.Unlock()
}

func (s *Server) sessionOrigin(id string) string {
	s.namesMu.Lock()
	defer s.namesMu.Unlock()
	return s.origins[id]
}

func (s *Server) forgetOrigin(id string) {
	s.namesMu.Lock()
	delete(s.origins, id)
	s.namesMu.Unlock()
}
