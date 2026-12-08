package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A second file goes to a running Neovim with --remote and --remote-expr, which send no keys. Checked
// against a real Neovim that is in insert mode, where keys sent to it would be typed into the file.
func TestARealNeovimInInsertModeGetsTheSecondFileAtItsLineAndNothingIsTyped(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("nvim is not installed")
	}
	root, err := os.MkdirTemp(os.Getenv("TMPDIR"), "nv") // short: a Unix socket path has room for about 104 bytes
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	one, two := filepath.Join(root, "one.txt"), filepath.Join(root, "+q two.txt") // a name that looks like a command
	if err := os.WriteFile(one, []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(two, []byte("1\n2\n3\n4\n5\n6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(root, "nv.sock")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	srv := exec.CommandContext(ctx, nvim, "--headless", "--listen", sock, "-u", "NONE", "-n", "-i", "NONE", one)
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Process.Kill(); _ = srv.Wait() }()
	ready := false
	for i := 0; i < 100 && !ready; i++ { // the socket file can exist before Neovim answers on it
		if _, err := os.Stat(sock); err == nil {
			ready = exec.CommandContext(ctx, nvim, "--server", sock, "--remote-expr", "1").Run() == nil
		}
		if !ready {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if !ready {
		t.Skip("this Neovim did not start listening")
	}
	expr := func(e string) string {
		out, err := exec.CommandContext(ctx, nvim, "--server", sock, "--remote-expr", e).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", e, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// put Neovim in insert mode, as a user in the middle of typing is
	if out, err := exec.CommandContext(ctx, nvim, "--server", sock, "--remote-send", "i").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for i := 0; i < 40 && !strings.HasPrefix(expr("mode()"), "i"); i++ {
		time.Sleep(25 * time.Millisecond)
	}
	if got := expr("mode()"); !strings.HasPrefix(got, "i") {
		t.Skipf("could not put this Neovim in insert mode (mode is %q)", got)
	}

	m := newModel(&fakeBackend{})
	m.opn.sock, m.opn.bin = sock, nvim
	if err := m.nvimOpen(two, 4); err != nil {
		t.Fatal(err)
	}
	if got := expr(`expand("%:p")`); got != two {
		t.Errorf("the current file is %q, want %q", got, two)
	}
	if got := expr(`line(".")`); got != "4" {
		t.Errorf("the cursor is on line %s, want 4", got)
	}
	// nothing was typed into either buffer
	if got := expr(`join(getbufline(bufnr("%"), 1, "$"), "|")`); got != "1|2|3|4|5|6" {
		t.Errorf("the second file's buffer is %q", got)
	}
	if got := expr(`join(getbufline(bufnr("one.txt"), 1, "$"), "|")`); got != "alpha|beta" {
		t.Errorf("the first file's buffer is %q", got)
	}
	if got := expr(`getbufvar(bufnr("%"), "&modified") + getbufvar(bufnr("one.txt"), "&modified")`); got != "0" {
		t.Errorf("a buffer was modified: %s", got)
	}
}
