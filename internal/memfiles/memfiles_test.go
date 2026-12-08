package memfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, p, body string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	d := t.TempDir()
	put(t, filepath.Join(d, "MEMORY.md"), "# Memory\n\nThe user likes Lemon tea.\nPrefers short answers.\n")
	put(t, filepath.Join(d, "SCRATCHPAD.md"), "- [ ] buy lemon\n- [x] done thing\n")
	put(t, filepath.Join(d, "daily", "2026-10-15.md"), "older log\n")
	put(t, filepath.Join(d, "daily", "2026-10-17.md"), "today: lemon tea again\nsecond line\n")
	put(t, filepath.Join(d, "notes.txt"), "not markdown")
	return d
}

func TestListOrdersLongTermScratchpadThenDailyNewestFirst(t *testing.T) {
	d := fixture(t)
	var names []string
	for _, f := range List(d) {
		names = append(names, f.Name+":"+f.Kind)
	}
	want := "MEMORY.md:long-term,SCRATCHPAD.md:scratchpad,daily/2026-10-17.md:daily,daily/2026-10-15.md:daily"
	if strings.Join(names, ",") != want {
		t.Fatalf("%v", names)
	}
	if f := List(d)[0]; f.Size == 0 || time.Since(f.Modified) > time.Hour {
		t.Fatalf("%+v", f)
	}
	if got := List(filepath.Join(d, "nope")); len(got) != 0 {
		t.Fatalf("a missing folder lists nothing: %v", got)
	}
}

func TestSearchFindsLinesWithAllWordsAnyCaseAndNeverWrites(t *testing.T) {
	d := fixture(t)
	before := snapshot(t, d)
	hits := Search(List(d), "LEMON tea")
	if len(hits) != 2 || hits[0].File != "MEMORY.md" || hits[0].Line != 3 || hits[1].File != "daily/2026-10-17.md" || hits[1].Line != 1 {
		t.Fatalf("%+v", hits)
	}
	if got := Search(List(d), "lemon"); len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	if got := Search(List(d), "  "); got != nil {
		t.Fatal("an empty query matches nothing")
	}
	if snapshot(t, d) != before {
		t.Fatal("search changed the folder")
	}
}

func TestSearchStopsAtTheCap(t *testing.T) {
	d := t.TempDir()
	put(t, filepath.Join(d, "MEMORY.md"), strings.Repeat("hit\n", 500))
	if got := Search(List(d), "hit"); len(got) != MaxHits {
		t.Fatalf("%d", len(got))
	}
}

func snapshot(t *testing.T, d string) string {
	var b strings.Builder
	_ = filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			info, _ := e.Info()
			c, _ := os.ReadFile(p)
			b.WriteString(p + info.ModTime().String() + string(c))
		}
		return nil
	})
	return b.String()
}

func TestDirHonoursTheEnvironmentVariable(t *testing.T) {
	t.Setenv("PI_MEMORY_DIR", "/x/mem")
	if Dir("/agent") != "/x/mem" {
		t.Fatal()
	}
	t.Setenv("PI_MEMORY_DIR", "")
	if Dir("/agent") != "/agent/memory" {
		t.Fatal()
	}
}
