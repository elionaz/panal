package daemon_test

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elionaz/panal/internal/protocol"
)

// envOf has run write the port variables of a shell session to a file
// and returns them as "PORT VITE_PORT PANAL_PORT" ("-" when unset).
func envOf(t *testing.T, run func(cmd string), dir, name string) string {
	t.Helper()
	out := filepath.Join(dir, name)
	run(`printf '%s %s %s' "${PORT:--}" "${VITE_PORT:--}" "${PANAL_PORT:--}" > ` + out)
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSessionPorts(t *testing.T) {
	c, p, stop := startDaemon(t)
	ctx := ctxT(t)
	repo := tempRepo(t)
	// Somewhere unlikely to be busy on a dev machine; base+1 is taken.
	base := 47310
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", base+1))
	if err != nil {
		t.Skipf("port %d busy: %v", base+1, err)
	}
	defer l.Close()
	os.WriteFile(filepath.Join(repo, ".panal.yaml"), []byte(fmt.Sprintf("ports:\n  base: %d\n  env: [PORT, VITE_PORT]\n", base)), 0o644)
	proj, err := c.ProjectAdd(ctx, repo, "ports")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	spawn := func(projectID string) protocol.SessionInfo {
		t.Helper()
		info, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: projectID, ProfileID: "shell"})
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	vars := func(id, name string) string {
		t.Helper()
		return envOf(t, func(cmd string) { runIn(t, c, id, cmd) }, out, name)
	}

	a, b := spawn(proj.ID), spawn(proj.ID)
	if a.Port != base || b.Port != base+2 {
		t.Fatalf("ports %d, %d; want %d, %d (%d is busy)", a.Port, b.Port, base, base+2, base+1)
	}
	want := func(port int) string { return fmt.Sprintf("%d %d %d", port, port, port) }
	if got := vars(a.ID, "a"); got != want(base) {
		t.Fatalf("a env = %q", got)
	}
	if got := vars(b.ID, "b"); got != want(base+2) {
		t.Fatalf("b env = %q", got)
	}

	// A project that did not ask: PANAL_PORT only, nothing shown.
	plain, err := c.ProjectAdd(ctx, t.TempDir(), "plain")
	if err != nil {
		t.Fatal(err)
	}
	q := spawn(plain.ID)
	if q.Port != 0 {
		t.Fatalf("port shown without ports.base: %d", q.Port)
	}
	if got := vars(q.ID, "q"); !strings.HasPrefix(got, "- - ") || strings.HasSuffix(got, " -") {
		t.Fatalf("plain env = %q (want only PANAL_PORT)", got)
	}

	// Resumed after a daemon restart: the same port.
	stop()
	c, stop = restartDaemon(t, p)
	defer stop()
	if _, err := c.Resume(ctx, b.ID, false); err != nil {
		t.Fatal(err)
	}
	if s := findSession(t, c, b.ID); s.Port != base+2 {
		t.Fatalf("resumed port = %d", s.Port)
	}
	if got := vars(b.ID, "b2"); got != want(base+2) {
		t.Fatalf("resumed env = %q", got)
	}
}

func TestSessionNamedPorts(t *testing.T) {
	c, p, stop := startDaemon(t)
	ctx := ctxT(t)
	repo := tempRepo(t)
	web, api := 47410, 47450
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", api))
	if err != nil {
		t.Skipf("port %d busy: %v", api, err)
	}
	defer l.Close()
	os.WriteFile(filepath.Join(repo, ".panal.yaml"), []byte(fmt.Sprintf("ports:\n  web: %d\n  api: {base: %d, env: [API_PORT, VITE_API_PORT]}\n", web, api)), 0o644)
	proj, err := c.ProjectAdd(ctx, repo, "named")
	if err != nil {
		t.Fatal(err)
	}
	spawn := func() protocol.SessionInfo {
		t.Helper()
		info, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: proj.ID, ProfileID: "shell"})
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	out := t.TempDir()
	vars := func(id, name string) string {
		t.Helper()
		f := filepath.Join(out, name)
		runIn(t, c, id, `printf '%s %s %s %s %s' "${PANAL_PORT:--}" "${WEB_PORT:--}" "${API_PORT:--}" "${VITE_API_PORT:--}" "${PORT:--}" > `+f)
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ports := func(s protocol.SessionInfo) string {
		var parts []string
		for _, p := range s.Ports {
			parts = append(parts, fmt.Sprintf("%s=%d%v", p.Name, p.Port, p.Env))
		}
		return fmt.Sprintf("%d %s", s.Port, strings.Join(parts, " "))
	}

	a, b := spawn(), spawn()
	if got, want := ports(a), fmt.Sprintf("%d web=%d[WEB_PORT] api=%d[API_PORT VITE_API_PORT]", web, web, api+1); got != want {
		t.Fatalf("a ports = %q, want %q", got, want)
	}
	if got, want := ports(b), fmt.Sprintf("%d web=%d[WEB_PORT] api=%d[API_PORT VITE_API_PORT]", web+1, web+1, api+2); got != want {
		t.Fatalf("b ports = %q, want %q", got, want)
	}
	if got, want := vars(b.ID, "b"), fmt.Sprintf("%d %d %d %d -", web+1, web+1, api+2, api+2); got != want {
		t.Fatalf("b env = %q, want %q", got, want)
	}

	// Resumed after a daemon restart: the same ports.
	stop()
	c, stop = restartDaemon(t, p)
	defer stop()
	if _, err := c.Resume(ctx, b.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, want := ports(findSession(t, c, b.ID)), ports(b); got != want {
		t.Fatalf("resumed ports = %q, want %q", got, want)
	}
	if got, want := vars(b.ID, "b2"), fmt.Sprintf("%d %d %d %d -", web+1, web+1, api+2, api+2); got != want {
		t.Fatalf("resumed env = %q, want %q", got, want)
	}
}
