package pi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const importHeader = `{"type":"session","version":3,"id":"abc-123","timestamp":"2026-10-18T05:17:54.559Z","cwd":"/work"}` + "\n"

func writeTemp(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestImportCopiesIntoTheSessionDirUnderPisNaming(t *testing.T) {
	src := writeTemp(t, t.TempDir(), "download.jsonl", importHeader+`{"type":"message"}`+"\n")
	dir := filepath.Join(t.TempDir(), "sessions")
	got, copied, err := ImportSession(src, dir)
	if err != nil || !copied {
		t.Fatalf("%v %v", copied, err)
	}
	if want := filepath.Join(dir, "2026-10-18T05-17-54-559Z_abc-123.jsonl"); got != want {
		t.Fatalf("%q want %q", got, want)
	}
	a, _ := os.ReadFile(src)
	b, _ := os.ReadFile(got)
	if string(a) != string(b) {
		t.Fatal("not a byte-for-byte copy")
	}
	if st, _ := os.Stat(got); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
}

func TestImportingTheSameFileAgainOpensTheEarlierCopyAndKeepsItsChanges(t *testing.T) {
	src := writeTemp(t, t.TempDir(), "s.jsonl", importHeader)
	dir := t.TempDir()
	first, _, _ := ImportSession(src, dir)
	if err := os.WriteFile(first, []byte(importHeader+"continued\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, copied, err := ImportSession(src, dir)
	if err != nil || copied || second != first {
		t.Fatalf("%q %v %v", second, copied, err)
	}
	if b, _ := os.ReadFile(first); !strings.Contains(string(b), "continued") {
		t.Fatal("the earlier copy was overwritten")
	}
}

func TestAFileAlreadyInTheSessionDirIsUsedInPlace(t *testing.T) {
	dir := t.TempDir()
	src := writeTemp(t, dir, "mine.jsonl", importHeader)
	got, copied, err := ImportSession(src, dir)
	if err != nil || copied || got != src {
		t.Fatalf("%q %v %v", got, copied, err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("a second file appeared: %v", entries)
	}
}

func TestImportRefusesAnythingThatIsNotASessionAndChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	d := t.TempDir()
	for name, body := range map[string]string{
		"text.txt":   "hello\n",
		"json.jsonl": `{"type":"message","id":"x"}` + "\n",
		"noid.jsonl": `{"type":"session"}` + "\n",
		"empty":      "",
		"binary":     "\x00\x01\x02",
	} {
		_, _, err := ImportSession(writeTemp(t, d, name, body), dir)
		if !errors.Is(err, ErrNotSession) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := ImportSession(d, dir); err == nil {
		t.Error("a folder must be refused")
	}
	if _, _, err := ImportSession(filepath.Join(d, "missing.jsonl"), dir); err == nil {
		t.Error("a missing file must be refused")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the session folder was created for a refused file")
	}
}

func TestAHostileIDCannotEscapeTheSessionDir(t *testing.T) {
	src := writeTemp(t, t.TempDir(), "x.jsonl", `{"type":"session","id":"../../evil","timestamp":"../x"}`+"\n")
	dir := filepath.Join(t.TempDir(), "sessions")
	got, _, err := ImportSession(src, dir)
	if err != nil || filepath.Dir(got) != dir {
		t.Fatalf("%q %v", got, err)
	}
}
