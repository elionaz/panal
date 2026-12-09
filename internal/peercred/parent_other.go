//go:build !darwin && !linux

package peercred

import (
	"path/filepath"
	"strings"
)

// Parent returns pid's parent pid (via ps).
func Parent(pid int) (int, error) {
	p, err := Lookup(pid)
	return p.PPID, err
}

// ParentComm returns pid's parent pid and its command name (via ps: the
// base name of the command line's first word).
func ParentComm(pid int) (int, string, error) {
	p, err := Lookup(pid)
	name := ""
	if f := strings.Fields(p.Command); len(f) > 0 {
		name = filepath.Base(f[0])
	}
	return p.PPID, name, err
}
