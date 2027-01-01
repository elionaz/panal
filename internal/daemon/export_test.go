package daemon

import (
	"time"

	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/status"
)

// SetAutoTiming shortens the automatic-delivery delays for a test; the
// returned func restores them.
func SetAutoTiming(delay, quiet, retry time.Duration) func() {
	d, q, r := autoDelay.get(), autoQuiet.get(), autoRetry.get()
	autoDelay.set(delay)
	autoQuiet.set(quiet)
	autoRetry.set(retry)
	return func() {
		autoDelay.set(d)
		autoQuiet.set(q)
		autoRetry.set(r)
	}
}

// SetContextTiming shortens how long the context guard waits after a
// turn end and between retries.
func SetContextTiming(delay, retry time.Duration) func() {
	d, r := ctxCompactDelay.get(), ctxRetry.get()
	ctxCompactDelay.set(delay)
	ctxRetry.set(retry)
	return func() {
		ctxCompactDelay.set(d)
		ctxRetry.set(r)
	}
}

// RecapReview is recapReview.
var RecapReview = recapReview

// SetReviewCloseDelay shortens how long a reviewer stays after its
// verdict; the returned func restores it.
func SetReviewCloseDelay(d time.Duration) func() {
	old := reviewCloseDelay.get()
	reviewCloseDelay.set(d)
	return func() { reviewCloseDelay.set(old) }
}

// SetReviewPoll shortens how often automatic reviews look at pull
// requests; the returned func restores it.
func SetReviewPoll(d time.Duration) func() {
	old := reviewPoll.get()
	reviewPoll.set(d)
	return func() { reviewPoll.set(old) }
}

// AutoChainMax is the automatic-delivery chain limit.
const AutoChainMax = autoChainMax

// CheckLiveness runs the daemon's live-session checks once (the shutdown
// one, a worktree's, and the worktree list's), for lock-order tests.
func (s *Server) CheckLiveness(projectID, worktreeID string) error {
	_ = s.liveSessions()
	_ = s.liveSessionIn(worktreeID)
	_, err := s.worktreeList(protocol.WorktreeListParams{ProjectID: projectID})
	return err
}

// NotifyState changes session id's state as a hook would, without the RPC.
func (s *Server) NotifyState(id string, st status.State) error {
	sess, err := s.lookup(id)
	if err != nil {
		return err
	}
	return sess.Notify(st)
}

// SetInstallCommand makes profile.install run cmd for every catalog agent
// (never a real install in tests); the returned func restores it.
func SetInstallCommand(cmd string) func() {
	prev := catalogInstall
	catalogInstall = func(id string) (string, string) {
		name, real := prev(id)
		if real == "" {
			return "", ""
		}
		return name, cmd
	}
	return func() { catalogInstall = prev }
}

// No test daemon finds the machine's browser unless it asks (SetBrowser).
func init() { browserFind = func(string, func(string) (string, error)) string { return "" } }

// SetBrowser makes the daemon find exe as the agents' browser; it returns
// the restore func.
func SetBrowser(exe string) func() {
	old := browserFind
	browserFind = func(string, func(string) (string, error)) string { return exe }
	return func() { browserFind = old }
}

// SetLaunchWait shortens how long a bot's launch waits for the user; the
// returned func restores it.
func SetLaunchWait(d time.Duration) func() {
	prev := launchWait
	launchWait = d
	return func() { launchWait = prev }
}

// OriginFromComm is originFromComm.
var OriginFromComm = originFromComm

// SetMaxAutoBotSessions changes how many bot sessions a project's
// auto-approval allows; the returned func restores it.
func SetMaxAutoBotSessions(n int) func() {
	prev := maxAutoBotSessions
	maxAutoBotSessions = n
	return func() { maxAutoBotSessions = prev }
}

// SetProjectPRPoll sets how often projects' pull requests are asked for.
func SetProjectPRPoll(d time.Duration) func() {
	old := projPRPoll.get()
	projPRPoll.set(d)
	return func() { projPRPoll.set(old) }
}

// SetProjectPRTTL sets how long what the hosts said is reused.
func SetProjectPRTTL(d time.Duration) func() {
	old := projPRTTL.get()
	projPRTTL.set(d)
	return func() { projPRTTL.set(old) }
}

// OwnRepo is ownRepo: remoteURL is one of the remotes of the repository
// in dir.
var OwnRepo = ownRepo

// SetOrigin marks a session as asked for by origin (as review.fix does).
func (s *Server) SetOrigin(id, origin string) { s.setOrigin(id, origin) }

// SetRolePoll shortens how often roles look at pull requests; the
// returned func restores it.
func SetRolePoll(d time.Duration) func() {
	old := rolePoll.get()
	rolePoll.set(d)
	return func() { rolePoll.set(old) }
}

// CloseReviewer closes session id the way a reviewer is closed once it
// gave its verdict (kill, wait for the exit, remove it); it returns when
// done.
func (s *Server) CloseReviewer(id string) {
	if sess, err := s.lookup(id); err == nil {
		s.closeReviewer(sess)
	}
}
