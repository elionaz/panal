package daemon_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/elionaz/panal/internal/daemon"
	"github.com/elionaz/panal/internal/paths"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/sessionstore"
)

func hasRecord(t *testing.T, p paths.Paths, id string) bool {
	t.Helper()
	st, _, err := sessionstore.Open(p.Sessions())
	if err != nil {
		t.Fatal(err)
	}
	_, ok := st.Get(id)
	return ok
}

// A session closed and removed right after it exits (closeReviewer's
// kill, wait, kill) loses its record like any exited session: it does
// not come back, suspended and impossible to resume, after a restart.
func TestClosedReviewerLeavesNoRecord(t *testing.T) {
	defer daemon.SetReviewCloseDelay(time.Millisecond)()
	dir, err := os.MkdirTemp("/tmp", "agt")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	p := paths.In(dir)
	if err := os.WriteFile(p.Profiles(), []byte(testProfiles), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, c, stop := startServer(t, p, func(daemon.Notification) {})
	proj, err := c.ProjectAdd(ctxT(t), t.TempDir(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	keep := spawnWith(t, c, proj.ID, "shell", "", "")
	rv := spawnWith(t, c, proj.ID, "shell", "", "")
	if !hasRecord(t, p, rv.ID) {
		t.Fatal("no record while it runs")
	}
	srv.CloseReviewer(rv.ID)
	waitFor(t, "its record gone", func() bool { return !hasRecord(t, p, rv.ID) })
	if err := c.Shutdown(ctxT(t), true); err != nil {
		t.Fatal(err)
	}
	stop()

	c, stop = restartDaemon(t, p)
	defer stop()
	list := mustSessions(t, c)
	if len(list) != 1 || list[0].ID != keep.ID || list[0].State != "suspended" {
		t.Fatalf("after restart: %+v", list)
	}
}

// Records already left behind: one of panal's own sessions whose
// worktree is gone is dropped at restore; the user's stays (suspended,
// its resume says why it fails).
func TestRestoreDropsPanalGhosts(t *testing.T) {
	c, p, stop := startDaemon(t)
	base := t.TempDir()
	mk := func(name string) string {
		d := filepath.Join(base, name)
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		return d
	}
	userDir, ghostDir := mk("user"), mk("ghost")
	up, err := c.ProjectAdd(ctxT(t), userDir, "user")
	if err != nil {
		t.Fatal(err)
	}
	gp, err := c.ProjectAdd(ctxT(t), ghostDir, "ghost")
	if err != nil {
		t.Fatal(err)
	}
	user := spawnWith(t, c, up.ID, "shell", "", "")
	ghost := spawnWith(t, c, gp.ID, "shell", "", "")
	if err := c.Shutdown(ctxT(t), true); err != nil {
		t.Fatal(err)
	}
	stop()
	st, _, err := sessionstore.Open(p.Sessions())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(ghost.ID, func(r *sessionstore.Record) bool { r.Origin = protocol.OriginReviewer; return true }); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{userDir, ghostDir} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}

	c, stop = restartDaemon(t, p)
	defer stop()
	list := mustSessions(t, c)
	if len(list) != 1 || list[0].ID != user.ID || list[0].State != "suspended" {
		t.Fatalf("after restart: %+v", list)
	}
	if hasRecord(t, p, ghost.ID) {
		t.Fatal("the ghost's record stays")
	}
}
