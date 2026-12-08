// Command vtspike runs a program in a PTY behind x/vt and prints what the
// emulator rendered. It checks that the
// library builds in our module graph, each program renders readably, and none
// hangs waiting for a terminal query.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/charmbracelet/x/vt"
	"github.com/charmbracelet/x/xpty"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: vtspike <seconds> <command> [args...]  (keys on stdin are not used)")
		os.Exit(2)
	}
	secs := 3
	fmt.Sscan(os.Args[1], &secs)
	const cols, rows = 120, 40
	em := vt.NewSafeEmulator(cols, rows)
	pty, err := xpty.NewPty(cols, rows)
	if err != nil {
		fmt.Println("pty:", err)
		os.Exit(1)
	}
	// the command to run is the program's argument by design (a developer spike, never built into creampi)
	cmd := exec.Command(os.Args[2], os.Args[3:]...) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if err := pty.Start(cmd); err != nil {
		fmt.Println("start:", err)
		os.Exit(1)
	}
	// reply pump: the emulator's query answers go back to the program
	go io.Copy(pty, em)
	var queries int
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := pty.Read(buf)
			if n > 0 {
				queries += strings.Count(string(buf[:n]), "\x1b[c") + strings.Count(string(buf[:n]), "\x1b[6n")
				em.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		fmt.Printf("[exited early: %v]\n", err)
	case <-time.After(time.Duration(secs) * time.Second):
		fmt.Println("[still running after", secs, "s: not hung on queries if the screen below is drawn]")
		_ = cmd.Process.Kill()
	}
	time.Sleep(200 * time.Millisecond)
	out := em.Render()
	fmt.Printf("[screen %dx%d, queries seen in output: %d, alt-screen cells below]\n", cols, rows, queries)
	lines := strings.Split(stripANSI(out), "\n")
	shown := 0
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			continue
		}
		fmt.Println(strings.TrimRight(l, " "))
		if shown++; shown >= 14 {
			break
		}
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
