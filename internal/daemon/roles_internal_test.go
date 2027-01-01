package daemon

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/repoconfig"
)

func TestGaveUpOn(t *testing.T) {
	run := func(key string, st string) protocol.RoleRun {
		return protocol.RoleRun{Key: key, State: st}
	}
	one := repoconfig.Role{Name: "changelog", On: repoconfig.OnPROpened, Attempts: 1}
	two := repoconfig.Role{Name: "ci-fixer", On: repoconfig.OnCIFailed, Attempts: 2}
	cases := []struct {
		name string
		r    repoconfig.Role
		runs []protocol.RoleRun // newest first
		key  string
		want bool
	}{
		// docs/roles.md's example: done once, the pull request is still open.
		{"done, moment stays", one, []protocol.RoleRun{run("open", protocol.RoleRunDone)}, "open", false},
		{"failed, moment stays", one, []protocol.RoleRun{run("open", protocol.RoleRunFailed)}, "open", true},
		{"working", one, []protocol.RoleRun{run("open", protocol.RoleRunRunning)}, "open", false},
		{"moment gone", two, []protocol.RoleRun{run("a", protocol.RoleRunFailed), run("a", protocol.RoleRunFailed)}, "", false},
		// Its pushes fixed two heads, the third still fails: not handled.
		{"new head after its attempts", two, []protocol.RoleRun{run("b", protocol.RoleRunDone), run("a", protocol.RoleRunDone)}, "c", true},
		{"last head done", two, []protocol.RoleRun{run("b", protocol.RoleRunDone), run("a", protocol.RoleRunFailed)}, "b", false},
		{"attempts left", two, []protocol.RoleRun{run("a", protocol.RoleRunFailed)}, "a", false},
		{"skipped counts for nothing", one, []protocol.RoleRun{run("open", protocol.RoleRunSkipped)}, "open", false},
	}
	for _, c := range cases {
		if got := gaveUpOn(c.r, c.runs, c.key); got != c.want {
			t.Errorf("%s: gaveUpOn = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRoleRunStale(t *testing.T) {
	now := time.Now()
	own := protocol.RoleRun{State: protocol.RoleRunRunning, Own: true, SessionID: "s", Key: "a", At: now}
	sent := own
	sent.Own = false
	merged := sent
	merged.On = repoconfig.OnPRMerged
	spawning := own
	spawning.SessionID = ""
	cases := []struct {
		name string
		run  protocol.RoleRun
		sess sessState
		open bool
		now  time.Time
		want bool
	}{
		{"own, working", own, sessLive, true, now, false},
		{"own, session gone", own, sessEnded, true, now, true},
		{"own, pull request closed: it ends with its session", own, sessLive, false, now, false},
		{"message, working", sent, sessLive, true, now, false},
		{"message, session gone", sent, sessEnded, true, now, true},
		{"message, pull request closed", sent, sessLive, false, now, true},
		{"message, too long", sent, sessLive, true, now.Add(roleMessageMax + time.Second), true},
		{"message after merge (pr-merged)", merged, sessLive, false, now, false},
		{"spawning", spawning, sessUnknown, true, now.Add(time.Minute), false},
		{"never started", spawning, sessUnknown, true, now.Add(roleSpawnGrace + time.Second), true},
		// Its id is given before the session starts: not found yet.
		{"starting", own, sessUnknown, true, now.Add(time.Second), false},
		{"removed long ago", own, sessUnknown, true, now.Add(roleSpawnGrace + time.Second), true},
		{"done", protocol.RoleRun{State: protocol.RoleRunDone, SessionID: "s"}, sessEnded, true, now, false},
	}
	for _, c := range cases {
		if got := roleRunStale(c.run, c.sess, c.open, c.now) != ""; got != c.want {
			t.Errorf("%s: stale = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRoleBusyMessages: a task sent as a message keeps the pull request
// busy, so a second role's moment waits (the session could not tell two
// tasks apart, and role done would close the wrong one).
func TestRoleBusyMessages(t *testing.T) {
	s := &Server{roles: loadRoles(filepath.Join(t.TempDir(), "roles.json"))}
	if s.roleBusy("p", 7) {
		t.Fatal("busy with no runs")
	}
	if err := s.roles.add(protocol.RoleRun{ID: "1", ProjectID: "p", Number: 7, Role: "greeter", State: protocol.RoleRunRunning, SessionID: "main"}); err != nil {
		t.Fatal(err)
	}
	if !s.roleBusy("p", 7) {
		t.Fatal("a message run in progress does not keep the pull request busy")
	}
	if s.roleBusy("p", 8) || s.roleBusy("q", 7) {
		t.Fatal("busy on another pull request")
	}
	_, _, _ = s.roles.update("1", func(r *protocol.RoleRun) { r.State = protocol.RoleRunDone })
	if s.roleBusy("p", 7) {
		t.Fatal("busy after the run ended")
	}
}
