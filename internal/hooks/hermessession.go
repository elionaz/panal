package hooks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Hermes Agent runs every session in one gateway process, started by the
// first one and detached from it: its hooks run there, with the gateway's
// environment (PANAL_SESSION of whichever session started it, or none) and
// its working directory. So a Hermes hook names its panal session by the
// payload's session_id, and the folder Hermes recorded for that session in
// its state.db, which the daemon matches with its Hermes sessions.

// hermesSessionID is what a Hermes session id looks like
// ("local-<hex>", "20261205_101500_ab12"), so it can go in a query.
var hermesSessionID = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,200}$`)

// HermesStateDB is the session store of the Hermes home this process runs
// for ($HERMES_HOME, which Hermes points at the routed profile's).
func HermesStateDB() string {
	return filepath.Join(filepath.Dir(HermesConfigPath()), "state.db")
}

// HermesSessionCwd is the folder Hermes recorded for session id in db,
// read with the sqlite3 command (read-only), "" when it cannot tell.
func HermesSessionCwd(ctx context.Context, db, id string) string {
	if !hermesSessionID.MatchString(id) {
		return ""
	}
	if _, err := os.Stat(db); err != nil {
		return ""
	}
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		bin = "/usr/bin/sqlite3"
		if _, err := os.Stat(bin); err != nil {
			return ""
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	query := "SELECT cwd FROM sessions WHERE id = '" + id + "' LIMIT 1;"
	out, err := exec.CommandContext(ctx, bin, "-readonly", "-batch", "-noheader", "-cmd", ".timeout 500", db, query).Output()
	if err != nil {
		return ""
	}
	cwd := strings.TrimSpace(string(out))
	if !filepath.IsAbs(cwd) {
		return ""
	}
	return filepath.Clean(cwd)
}
