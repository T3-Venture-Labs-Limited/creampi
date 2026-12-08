package pi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeSession(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestScanReadsNameFirstMessageAndCountAndCaches(t *testing.T) {
	dir := t.TempDir()
	body := `{"type":"session","version":3,"id":"sid-1","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/work"}
{"type":"message","id":"a","parentId":null,"timestamp":"2026-10-16T00:00:01.000Z","message":{"role":"user","content":[{"type":"text","text":"fix the build"}]}}
{"type":"message","id":"b","parentId":"a","timestamp":"2026-10-16T00:00:02.000Z","message":{"role":"assistant","content":[{"type":"text","text":"on it"}]}}
{"type":"session_info","id":"c","parentId":"b","timestamp":"2026-10-16T00:00:03.000Z","name":"auth refactor"}
`
	writeSession(t, dir, "2026-10-16T00-00-00-000Z_sid-1.jsonl", body)
	writeSession(t, dir, "notes.txt", "nope")
	cache := Cache{}
	got := Scan(dir, cache)
	if len(got) != 1 || got[0].Name != "auth refactor" || got[0].First != "fix the build" || got[0].Messages != 2 || got[0].Cwd != "/work" || got[0].ID != "sid-1" {
		t.Fatalf("%+v", got)
	}
	// a second scan uses the cache and ignores a content change until mtime moves
	writeSession(t, dir, "2026-10-16T00-00-00-000Z_sid-1.jsonl", body+`{"type":"message","id":"d","parentId":"c","timestamp":"2026-10-16T00:00:04.000Z","message":{"role":"user","content":"again"}}`+"\n")
	_ = os.Chtimes(got[0].File, time.Now(), cache[got[0].File].Mod)
	again := Scan(dir, cache)
	if again[0].Messages != 2 {
		t.Fatal("cache should have kept the old summary")
	}
	future := time.Now().Add(time.Second)
	_ = os.Chtimes(got[0].File, future, future)
	fresh := Scan(dir, cache)
	if fresh[0].Messages != 3 {
		t.Fatalf("mtime change should rescan, got %d", fresh[0].Messages)
	}
}

func TestScanAllReadsEveryFolder(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "sessions", "--work-a--")
	b := filepath.Join(root, "sessions", "--work-b--")
	hdr := `{"type":"session","version":3,"id":"%s","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/x"}` + "\n"
	writeSession(t, a, "2026-10-16T00-00-00_a.jsonl", hdr+"{\"type\":\"message\",\"id\":\"1\",\"parentId\":null,\"timestamp\":\"2026-10-16T00:00:01.000Z\",\"message\":{\"role\":\"user\",\"content\":\"from a\"}}\n")
	// fix header id simply by writing a valid header
	writeSession(t, a, "2026-10-16T00-00-00_a.jsonl", `{"type":"session","version":3,"id":"aaa","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/a"}`+"\n"+`{"type":"message","id":"1","parentId":null,"timestamp":"2026-10-16T00:00:01.000Z","message":{"role":"user","content":"from a"}}`+"\n")
	writeSession(t, b, "2026-10-16T00-00-01_b.jsonl", `{"type":"session","version":3,"id":"bbb","timestamp":"2026-10-16T00:00:01.000Z","cwd":"/b"}`+"\n"+`{"type":"message","id":"1","parentId":null,"timestamp":"2026-10-16T00:00:02.000Z","message":{"role":"user","content":"from b"}}`+"\n")
	got := ScanAll(root, nil)
	if len(got) != 2 {
		t.Fatalf("got %d %+v", len(got), got)
	}
}

// ---- the fast reader must agree with the simple one -------------------------

func sessLine(kind, role, text string) string {
	switch kind {
	case "info":
		return `{"type":"session_info","id":"i","parentId":null,"timestamp":"2026-10-16T00:00:03.000Z","name":"` + text + `"}`
	}
	return `{"type":"message","id":"m","parentId":null,"timestamp":"2026-10-16T00:00:01.000Z","message":{"role":"` + role + `","content":[{"type":"text","text":"` + text + `"}]}}`
}

func TestFastReaderMatchesTheSimpleOne(t *testing.T) {
	dir := t.TempDir()
	huge := strings.Repeat("x", 3<<20) // a 3 MB tool result: longer than the read buffer
	cases := map[string]string{
		"basic":                      sessLine("m", "user", "hello") + "\n" + sessLine("m", "assistant", "hi") + "\n",
		"toolresult-first-then-user": sessLine("m", "toolResult", huge) + "\n" + sessLine("m", "user", "after the big one") + "\n" + sessLine("m", "assistant", huge) + "\n",
		"huge-first-user":            sessLine("m", "user", huge) + "\n" + sessLine("m", "assistant", "ok") + "\n",
		"named-twice":                sessLine("m", "user", "q") + "\n" + sessLine("info", "", "one") + "\n" + sessLine("info", "", "two") + "\n",
		"no-final-newline":           strings.TrimSuffix(sessLine("m", "user", "no newline"), "\n"),
		"crlf":                       strings.ReplaceAll(sessLine("m", "user", "windows")+"\n", "\n", "\r\n"),
		"junk-line":                  "not json\n" + sessLine("m", "user", "after junk") + "\n",
		"tool-text-mentions-roles":   sessLine("m", "toolResult", `\"role\":\"user\"`) + "\n" + sessLine("m", "assistant", "a") + "\n",
		"image-user":                 `{"type":"message","id":"m","message":{"role":"user","content":[{"type":"image","data":"` + huge + `"},{"type":"text","text":"look"}]}}` + "\n",
	}
	for name, body := range cases {
		hdr := `{"type":"session","version":3,"id":"sid","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/w","parentSession":"/p.jsonl"}` + "\n"
		f := writeSession(t, dir, name+".jsonl", hdr+body)
		now := time.Now()
		got, err1 := summarize(f, now)
		want, err2 := summarizeReference(f, now)
		if (err1 == nil) != (err2 == nil) {
			t.Errorf("%s: errors differ: %v vs %v", name, err1, err2)
			continue
		}
		if got != want {
			t.Errorf("%s:\n fast %+v\n slow %+v", name, got, want)
		}
	}
}

func TestNotASessionIsSkipped(t *testing.T) {
	dir := t.TempDir()
	writeSession(t, dir, "empty.jsonl", "")
	writeSession(t, dir, "other.jsonl", `{"type":"message"}`+"\n")
	if got := Scan(dir, nil); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// Optional: compare both readers on a real profile's sessions (read-only).
func TestFastReaderMatchesOnRealSessions(t *testing.T) {
	root := os.Getenv("CREAMPI_REAL_SESSIONS")
	if root == "" {
		t.Skip("set CREAMPI_REAL_SESSIONS to a sessions folder to compare on real data")
	}
	files, _ := filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
	bad := 0
	for _, f := range files {
		st, _ := os.Stat(f)
		got, e1 := summarize(f, st.ModTime())
		want, e2 := summarizeReference(f, st.ModTime())
		if (e1 == nil) != (e2 == nil) || got != want {
			bad++
			if bad <= 3 {
				t.Errorf("%s\n fast %+v\n slow %+v", filepath.Base(f), got, want)
			}
		}
	}
	t.Logf("%d files compared, %d differ", len(files), bad)
}

// ---- the latest user message, read from the end of the file -

func TestLastUserMessageComesFromTheEndAndSkipsToolOutput(t *testing.T) {
	dir := t.TempDir()
	huge := strings.Repeat("x", 600*1024) // longer than the window
	body := `{"type":"session","version":3,"id":"s","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/w"}` + "\n" +
		sessLine("m", "user", "the first question") + "\n" +
		sessLine("m", "assistant", "an answer") + "\n" +
		sessLine("m", "user", "the latest question") + "\n" +
		sessLine("m", "toolResult", huge) + "\n"
	f := writeSession(t, dir, "a.jsonl", body)
	if got := LastUserMessage(f); got != "the latest question" {
		// the window (256 KB) is smaller than the tool output: the user line is out of reach
		if got != "" {
			t.Fatalf("got %q", got)
		}
	}
	small := writeSession(t, dir, "b.jsonl", strings.Replace(body, huge, "short result", 1))
	if got := LastUserMessage(small); got != "the latest question" {
		t.Fatalf("got %q", got)
	}
}

func TestLastUserMessageEdges(t *testing.T) {
	dir := t.TempDir()
	hdr := `{"type":"session","version":3,"id":"s","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/w"}` + "\n"
	cases := map[string]struct{ body, want string }{
		"only assistant":   {hdr + sessLine("m", "assistant", "hi") + "\n", ""},
		"empty file":       {"", ""},
		"no final newline": {hdr + sessLine("m", "user", "no newline at the end"), "no newline at the end"},
		"crlf":             {hdr + strings.ReplaceAll(sessLine("m", "user", "windows")+"\n", "\n", "\r\n"), "windows"},
		"a later image-only user falls back to the text one": {
			hdr + sessLine("m", "user", "with text") + "\n" + `{"type":"message","id":"i","message":{"role":"user","content":[{"type":"image","data":"abc"}]}}` + "\n", "with text"},
	}
	for name, c := range cases {
		f := writeSession(t, dir, strings.ReplaceAll(name, " ", "_")+".jsonl", c.body)
		if got := LastUserMessage(f); got != c.want {
			t.Errorf("%s: got %q want %q", name, got, c.want)
		}
	}
	if LastUserMessage(filepath.Join(dir, "missing.jsonl")) != "" {
		t.Error("a missing file has no message")
	}
	long := writeSession(t, dir, "long.jsonl", hdr+sessLine("m", "user", strings.Repeat("y", 500))+"\n")
	if n := len([]rune(LastUserMessage(long))); n != FirstMax {
		t.Errorf("clipped to %d, got %d", FirstMax, n)
	}
}
