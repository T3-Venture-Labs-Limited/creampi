package pi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sessionFile(t *testing.T, dir, name string, lines ...string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	head := `{"type":"session","version":3,"id":"` + name + `","cwd":"/w"}`
	if err := os.WriteFile(p, []byte(head+"\n"+strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func userLine(text, at string) string {
	return `{"type":"message","id":"x","timestamp":"` + at + `","message":{"role":"user","content":[{"type":"text","text":"` + text + `"}]}}`
}

func TestUserPromptsReadsOnlyWhatTheUserTyped(t *testing.T) {
	dir := t.TempDir()
	huge := `{"type":"message","id":"t","message":{"role":"toolResult","content":[{"type":"text","text":"` + strings.Repeat("x", 3*lineBuf) + `"}]}}`
	f := sessionFile(t, dir, "a.jsonl",
		userLine("fix the fee rounding", "2026-12-01T09:00:00.000Z"),
		`{"type":"message","id":"a","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}`,
		huge,
		`{"type":"message","id":"s","message":{"role":"user","content":"a plain string prompt"}}`,
		userLine("   ", "2026-12-01T09:02:00.000Z"),
		`{"type":"session_info","name":"fees"}`,
	)
	got := UserPrompts(f)
	if len(got) != 2 || got[0].Text != "fix the fee rounding" || got[1].Text != "a plain string prompt" {
		t.Fatalf("%+v", got)
	}
	if want := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC); !got[0].At.Equal(want) || got[0].File != f || !got[1].At.IsZero() {
		t.Fatalf("times and files: %+v", got)
	}
	if UserPrompts(filepath.Join(dir, "missing.jsonl")) != nil {
		t.Fatal("a missing file has no prompts")
	}
}

func TestRecentPromptsAreNewestFirstOnceEachAndSkipTheOpenSession(t *testing.T) {
	dir := t.TempDir()
	sessionFile(t, dir, "2026-11-01_a.jsonl", userLine("oldest", "2026-11-01T09:00:00.000Z"), userLine("run the tests", "2026-11-01T09:05:00.000Z"))
	sessionFile(t, dir, "2026-11-02_b.jsonl", userLine("middle", "2026-11-02T09:00:00.000Z"), userLine("run the tests", "2026-11-02T09:05:00.000Z"))
	open := sessionFile(t, dir, "2026-11-03_c.jsonl", userLine("typed in the open session", "2026-11-03T09:00:00.000Z"))
	var texts []string
	for _, p := range RecentPrompts(dir, open, 10, 10) {
		texts = append(texts, p.Text)
	}
	if got := strings.Join(texts, " | "); got != "run the tests | middle | oldest" {
		t.Fatalf("%s", got)
	}
	if got := RecentPrompts(dir, open, 1, 10); len(got) != 2 || got[1].Text != "middle" {
		t.Fatalf("one session back: %+v", got)
	}
	if got := RecentPrompts(dir, open, 10, 1); len(got) != 1 {
		t.Fatalf("limit: %+v", got)
	}
}
