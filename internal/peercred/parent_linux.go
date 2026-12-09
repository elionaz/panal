//go:build linux

package peercred

import (
	"os"
	"strconv"
	"strings"
)

// Parent returns pid's parent pid (from /proc/<pid>/stat).
func Parent(pid int) (int, error) {
	ppid, _, err := ParentComm(pid)
	return ppid, err
}

// ParentComm returns pid's parent pid and its command name (the kernel's
// short name, at most 15 bytes), from /proc/<pid>/stat.
func ParentComm(pid int) (int, string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, "", err
	}
	// pid (comm) state ppid …; comm may contain spaces and parentheses.
	s := string(b)
	open, i := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || i < open {
		return 0, "", ErrNoProcess
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0, "", ErrNoProcess
	}
	ppid, err := strconv.Atoi(f[1])
	return ppid, s[open+1 : i], err
}
