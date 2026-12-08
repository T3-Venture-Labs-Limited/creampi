package sessionwatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

type piMem struct{ ids []string } // what Pi lists, in append order

func (p *piMem) entries(_ context.Context, since string) ([]string, error) {
	if since == "" {
		return append([]string(nil), p.ids...), nil
	}
	for i, id := range p.ids {
		if id == since {
			return append([]string(nil), p.ids[i+1:]...), nil
		}
	}
	return nil, errors.New("unknown since id")
}

func line(typ, id string) string { return fmt.Sprintf(`{"type":%q,"id":%q}`+"\n", typ, id) }

func appendFile(t *testing.T, p, s string) {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(s); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T) (string, *piMem, *Watcher) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.jsonl")
	appendFile(t, p, line("session", "hdr")+line("message", "a1")+line("message", "a2"))
	mem := &piMem{ids: []string{"a1", "a2"}}
	w := New(p, mem.entries)
	if err := w.Baseline(); err != nil {
		t.Fatal(err)
	}
	return p, mem, w
}

// piWrites mimics Pi: entry in memory first, then in the file.
func piWrites(t *testing.T, p string, mem *piMem, typ, id string) {
	t.Helper()
	mem.ids = append(mem.ids, id)
	appendFile(t, p, line(typ, id))
}

func poll(t *testing.T, w *Watcher) []string {
	t.Helper()
	f, err := w.Poll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestOwnWritesRaiseNothing(t *testing.T) {
	p, mem, w := setup(t)
	for _, c := range []struct{ typ, id string }{
		{"message", "u1"}, {"message", "as1"}, {"model_change", "m1"}, {"message", "bash1"}, {"custom_message", "idle1"},
	} {
		piWrites(t, p, mem, c.typ, c.id)
		if f := poll(t, w); len(f) != 0 {
			t.Fatalf("%s flagged: %v", c.typ, f)
		}
	}
	if f := poll(t, w); len(f) != 0 {
		t.Fatal(f)
	}
}

func TestExternalAppendIsReportedOnceAndThenOwnWritesStillQuiet(t *testing.T) {
	p, mem, w := setup(t)
	piWrites(t, p, mem, "message", "u1")
	appendFile(t, p, line("message", "evil1"))
	if f := poll(t, w); len(f) != 1 || f[0] != "evil1" {
		t.Fatalf("got %v", f)
	}
	if f := poll(t, w); len(f) != 0 {
		t.Fatalf("reported twice: %v", f)
	}
	piWrites(t, p, mem, "message", "u2") // the since cursor must still work
	if f := poll(t, w); len(f) != 0 {
		t.Fatalf("own write after a foreign one flagged: %v", f)
	}
}

func TestForeignEntryBetweenOwnOnesIsFound(t *testing.T) {
	p, mem, w := setup(t)
	mem.ids = append(mem.ids, "u1")
	appendFile(t, p, line("message", "u1")+line("message", "evil")+line("message", "u1b"))
	mem.ids = append(mem.ids, "u1b")
	f := poll(t, w)
	if len(f) != 1 || f[0] != "evil" {
		t.Fatalf("got %v", f)
	}
}

func TestPartialLineIsBufferedUntilComplete(t *testing.T) {
	p, mem, w := setup(t)
	mem.ids = append(mem.ids, "u1")
	whole := line("message", "u1")
	appendFile(t, p, whole[:15])
	if f := poll(t, w); len(f) != 0 {
		t.Fatalf("partial line flagged: %v", f)
	}
	appendFile(t, p, whole[15:])
	if f := poll(t, w); len(f) != 0 {
		t.Fatalf("completed own line flagged: %v", f)
	}
	appendFile(t, p, "garbage not json\n")
	if f := poll(t, w); len(f) != 1 || f[0] != Unreadable {
		t.Fatalf("garbage line: %v", f)
	}
}

func TestPiErrorKeepsIdsForTheNextPoll(t *testing.T) {
	p, mem, w := setup(t)
	mem.ids = append(mem.ids, "u1")
	appendFile(t, p, line("message", "u1"))
	fail := true
	w.entries = func(ctx context.Context, s string) ([]string, error) {
		if fail {
			return nil, errors.New("pi busy")
		}
		return mem.entries(ctx, s)
	}
	if _, err := w.Poll(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	fail = false
	if f := poll(t, w); len(f) != 0 {
		t.Fatalf("flagged after retry: %v", f)
	}
}

func TestShrunkFileIsRebaselinedFromPi(t *testing.T) {
	p, mem, w := setup(t)
	// Pi rewrites the file smaller with the same entries (compacting migration).
	if err := os.WriteFile(p, []byte(line("session", "hdr")+line("message", "a1")), 0o600); err != nil {
		t.Fatal(err)
	}
	mem.ids = []string{"a1"}
	if f := poll(t, w); len(f) != 0 {
		t.Fatalf("own rewrite flagged: %v", f)
	}
	// and a foreign append afterwards is still caught
	appendFile(t, p, line("message", "evil"))
	if f := poll(t, w); len(f) != 1 {
		t.Fatalf("got %v", f)
	}
}

func TestReplacedFileWithForeignContentIsFlagged(t *testing.T) {
	p, mem, w := setup(t)
	tmp := p + ".new"
	if err := os.WriteFile(tmp, []byte(line("session", "hdr")+line("message", "a1")+line("message", "a2")+line("message", "evil")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p); err != nil { // new inode, bigger file
		t.Fatal(err)
	}
	_ = mem
	if f := poll(t, w); len(f) != 1 || f[0] != "evil" {
		t.Fatalf("got %v", f)
	}
}

func TestFileThatAppearsLaterIsAccepted(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new.jsonl")
	mem := &piMem{}
	w := New(p, mem.entries)
	if err := w.Baseline(); err != nil {
		t.Fatal(err)
	}
	if f := poll(t, w); len(f) != 0 {
		t.Fatal(f)
	}
	appendFile(t, p, line("session", "hdr"))
	piWrites(t, p, mem, "message", "u1")
	if f := poll(t, w); len(f) != 0 {
		t.Fatalf("own first write flagged: %v", f)
	}
}
