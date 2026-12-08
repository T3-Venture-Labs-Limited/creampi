//go:build !linux

package shell

import "syscall"

// childAttr gives a shell session's program its own session, with the PTY as its controlling
// terminal. Only Linux has Pdeathsig; elsewhere a program creampi did not get to clean up is
// hung up when its PTY closes with the process.
func childAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true, Setctty: true}
}
