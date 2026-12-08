//go:build linux

package shell

import "syscall"

// childAttr gives a shell session's program its own session, with the PTY as its controlling
// terminal. Linux can also ask the kernel to hang the program up if creampi dies without cleaning
// up (Pdeathsig).
func childAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true, Setctty: true, Pdeathsig: syscall.SIGKILL}
}
