package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeTurn streams a write call for path with content, as Pi does, then runs it.
func writeTurn(m *Model, id, path, content string) {
	args, _ := json.Marshal(map[string]any{"path": path, "content": content})
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("toolcall_start", `,"contentIndex":0,"id":"`+id+`","toolName":"write"`))
	m.Update(upd("toolcall_end", `,"contentIndex":0,"toolCall":{"type":"toolCall","id":"`+id+`","name":"write","arguments":`+string(args)+`}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"`+id+`","toolName":"write","args":`+string(args)+`}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"`+id+`","toolName":"write","result":{"content":[{"type":"text","text":"Wrote it"}]},"isError":false,"durationMs":3}`))
}

// A write is drawn as what it changed because creampi looked at the file when the
// call's arguments were complete, before Pi ran it.
func TestAWriteToANewFileIsLabelledAndOneOverAnExistingFileIsADiff(t *testing.T) {
	dir := t.TempDir()
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.cwd = dir

	writeTurn(m, "w1", "fresh.txt", "one\ntwo\n")
	if out := screen(m); !strings.Contains(out, "new file · +2 −0") {
		t.Fatalf("a new file:\n%s", out)
	}

	if err := os.WriteFile(filepath.Join(dir, "old.txt"), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeTurn(m, "w2", "old.txt", "one\nTWO\n")
	out := screen(m)
	if !strings.Contains(out, "old.txt +1 −1") || strings.Contains(out, "old.txt new file") {
		t.Fatalf("an overwrite:\n%s", out)
	}
	if !strings.Contains(out, "-two") || !strings.Contains(out, "+TWO") {
		t.Fatalf("the diff against the old contents is missing:\n%s", out)
	}
}

func TestAFileTooBigOrNotAFileLeavesTheWriteWithoutABefore(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(big, []byte(strings.Repeat("x\n", maxBefore)), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.cwd = dir
	writeTurn(m, "w1", "big.txt", "small\n")
	writeTurn(m, "w2", ".", "x\n") // a directory
	out := screen(m)
	if strings.Contains(out, "new file") {
		t.Fatalf("an unreadable before is not a new file:\n%s", out)
	}
	if !strings.Contains(out, "+small") {
		t.Fatalf("the written content is still shown:\n%s", out)
	}
}

func TestAnEditsDiffGrowsWhileItsArgumentsStreamAndTheFinalDiffReplacesIt(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	now := time.Date(2026, 10, 18, 12, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return now }
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	m.Update(upd("toolcall_start", `,"contentIndex":0,"id":"e1","toolName":"edit"`))
	delta := func(s string) {
		now = now.Add(100 * time.Millisecond) // past the throttle
		b, _ := json.Marshal(s)
		m.Update(upd("toolcall_delta", `,"contentIndex":0,"delta":`+string(b)))
	}
	delta(`{"path":"a.go","edits":[{"oldText":"a := 1","newText":"a := `)
	first := screen(m)
	if !strings.Contains(first, "edit a.go pending ·") || !strings.Contains(first, "-a := 1") {
		t.Fatalf("a pending diff before the call is complete:\n%s", first)
	}
	delta(`2\n\tb := 3`)
	if out := screen(m); !strings.Contains(out, "b := 3") {
		t.Fatalf("the diff did not grow:\n%s", out)
	}

	// deltas inside the throttle window are not decoded one by one
	row, _ := m.list.Get("t:e1")
	before := row.Version()
	for i := 0; i < 20; i++ {
		b, _ := json.Marshal("x")
		m.Update(upd("toolcall_delta", `,"contentIndex":0,"delta":`+string(b)))
	}
	if row.Version() != before {
		t.Fatal("deltas within 60 ms must not each redraw the row")
	}

	m.Update(upd("toolcall_end", `,"contentIndex":0,"toolCall":{"type":"toolCall","id":"e1","name":"edit","arguments":{"path":"a.go","edits":[{"oldText":"a := 1","newText":"a := 2\n\tb := 3\n\tc := 4"}]}}`))
	m.Update(ev("tool_execution_start", `{"toolCallId":"e1","toolName":"edit","args":{"path":"a.go","edits":[{"oldText":"a := 1","newText":"a := 2\n\tb := 3\n\tc := 4"}]}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"e1","toolName":"edit","result":{"content":[{"type":"text","text":"ok"}]},"isError":false,"durationMs":3}`))
	if out := screen(m); strings.Contains(out, "pending") || !strings.Contains(out, "c := 4") || !strings.Contains(out, "edit a.go +3 −1") {
		t.Fatalf("the final diff replaces the preview:\n%s", out)
	}
}
