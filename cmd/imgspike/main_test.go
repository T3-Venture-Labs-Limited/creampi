package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// run builds and runs the spike with a controlled environment and returns the
// bytes it wrote. A stand-in `tmux` on PATH answers the passthrough query.
func run(t *testing.T, env []string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "imgspike")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	cmd.Env = append([]string{"PATH=" + dir + ":" + os.Getenv("PATH"), "HOME=" + dir}, env...)
	cmd.Stdin = strings.NewReader("\n")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	return out.String()
}

func fakeTmux(t *testing.T, answer string) string {
	t.Helper()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "tmux"), []byte("#!/bin/sh\necho "+answer+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestOutsideTmuxSendsPlainGraphicsAndPlaceholders(t *testing.T) {
	out := run(t, []string{"TERM_PROGRAM=ghostty", "TERM=xterm-ghostty"})
	if !strings.Contains(out, "\x1b_Ga=T,U=1,f=100,i=7,c=") {
		t.Fatal("no upload sequence")
	}
	if strings.Contains(out, "\x1bPtmux;") {
		t.Fatal("tmux wrapper used outside tmux")
	}
	if n := strings.Count(out, "\U0010EEEE"); n < 10 {
		t.Fatalf("only %d placeholder cells", n)
	}
	if !strings.Contains(out, "\x1b[38;5;7m") || !strings.Contains(out, "\x1b_Ga=d,d=I,i=7") {
		t.Fatal("missing id colour or delete")
	}
	if !strings.HasSuffix(strings.TrimSpace(out), "no picture, no leftover pixels).") {
		t.Fatalf("tail: %q", out[max(len(out)-80, 0):])
	}
}

func TestInsideTmuxWithPassthroughWrapsEverySequence(t *testing.T) {
	d := fakeTmux(t, "all")
	out := run(t, []string{"TMUX=/x,1,0", "TERM_PROGRAM=tmux", "GHOSTTY_RESOURCES_DIR=/x", "PATH=" + d + ":" + os.Getenv("PATH")})
	if !strings.Contains(out, "\x1bPtmux;\x1b\x1b_Ga=T,U=1,f=100,i=7,c=") {
		t.Fatal("upload not wrapped for tmux")
	}
	if !strings.Contains(out, "\x1bPtmux;\x1b\x1b_Ga=d,d=I,i=7") {
		t.Fatal("delete not wrapped for tmux")
	}
	plain := strings.ReplaceAll(out, "\x1bPtmux;", "")
	if strings.Contains(strings.ReplaceAll(strings.ReplaceAll(plain, "\x1b\x1b", ""), "\x1b\\", ""), "\x1b_G") {
		t.Fatal("an unwrapped graphics sequence leaked")
	}
	if strings.Count(out, "\U0010EEEE") < 10 {
		t.Fatal("placeholders are text and must not be wrapped away")
	}
}

func TestInsideTmuxWithoutPassthroughDrawsNothing(t *testing.T) {
	d := fakeTmux(t, "off")
	out := run(t, []string{"TMUX=/x,1,0", "GHOSTTY_RESOURCES_DIR=/x", "PATH=" + d + ":" + os.Getenv("PATH")})
	if strings.Contains(out, "\x1b_G") || strings.Contains(out, "\U0010EEEE") {
		t.Fatal("graphics sent although tmux would drop them")
	}
	if !strings.Contains(out, "allow-passthrough") {
		t.Fatalf("no explanation: %q", out)
	}
}
