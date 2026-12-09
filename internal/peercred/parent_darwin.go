//go:build darwin

package peercred

import (
	"bytes"

	"golang.org/x/sys/unix"
)

// Parent returns pid's parent pid (sysctl kern.proc.pid: no process spawned).
func Parent(pid int) (int, error) {
	ppid, _, err := ParentComm(pid)
	return ppid, err
}

// ParentComm returns pid's parent pid and its command name (the kernel's
// short name, at most 16 bytes).
func ParentComm(pid int) (int, string, error) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, "", err
	}
	if kp.Proc.P_pid != int32(pid) {
		return 0, "", ErrNoProcess
	}
	comm := kp.Proc.P_comm[:]
	if i := bytes.IndexByte(comm, 0); i >= 0 {
		comm = comm[:i]
	}
	return int(kp.Eproc.Ppid), string(comm), nil
}
