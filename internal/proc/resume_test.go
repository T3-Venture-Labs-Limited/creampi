package proc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// A session made in another folder is resumed with switch_session, tool
// commands run there, and a rename is stored where plain Pi's picker reads it.
func TestResumeFromAnotherFolderAndRename(t *testing.T) {
	e := harness.New(t)
	folderB := filepath.Join(e.Root, "folder-b")
	if err := os.MkdirAll(folderB, 0o700); err != nil {
		t.Fatal(err)
	}
	sb := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	sb.Cwd = folderB
	rb, err := Start(context.Background(), sb)
	if err != nil {
		t.Fatal(err)
	}
	prompt(t, rb, "made in B")
	fileB := rb.SessionFile()
	rb.Stop()

	r, err := Start(context.Background(), spec(t, e, pi.Target{New: true, ID: pi.NewID()}))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Stop()
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "switch_session", "sessionPath": fileB}); err != nil {
		t.Fatal(err)
	}
	if err := r.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := bash(t, r, "pwd"); got != folderB {
		t.Fatalf("pwd %q want %q", got, folderB)
	}
	if _, err := r.Client().Call(context.Background(), map[string]any{"type": "set_session_name", "name": "auth refactor"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(fileB)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"name":"auth refactor"`) {
		t.Fatal("renamed session file does not contain the name plain pi --resume shows")
	}
}
