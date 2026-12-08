package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// liveTurn plays a whole turn as Pi sends it: n calls of read, each succeeding (or
// the one at index fail failing), then the answer text, then agent_settled.
func liveTurn(m *Model, tag string, n, fail int) {
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"go"}]}}`))
	m.Update(ev("message_end", `{"message":{"role":"user","content":[{"type":"text","text":"go"}]}}`))
	m.Update(ev("message_start", `{"message":{"role":"assistant","content":[]}}`))
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("%s%d", tag, i)
		args := `{"path":"f` + fmt.Sprint(i) + `.go"}`
		m.Update(ev("tool_execution_start", `{"toolCallId":"`+id+`","toolName":"read","args":`+args+`}`))
		res, _ := json.Marshal("package f")
		m.Update(ev("tool_execution_end", `{"toolCallId":"`+id+`","toolName":"read","result":{"content":[{"type":"text","text":`+string(res)+`}]},"isError":`+fmt.Sprint(i == fail)+`,"durationMs":1000}`))
	}
	m.Update(upd("text_start", `,"contentIndex":0`))
	m.Update(upd("text_end", `,"contentIndex":0,"content":"All finished."`))
	m.Update(ev("message_end", `{"message":{"role":"assistant","content":[{"type":"text","text":"All finished."}]}}`))
	m.Update(ev("agent_settled", `{}`))
}

func TestAFinishedCleanTurnFoldsAtTheEndAndAFailedOneDoesNot(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 50)
	liveTurn(m, "a", 4, -1)
	out := screen(m)
	if !strings.Contains(out, "4 tools · read 4 · 4.0s") || strings.Contains(out, "✓ read") || !strings.Contains(out, "All finished.") {
		t.Fatalf("a clean turn folds:\n%s", out)
	}

	m2 := newModel(&fakeBackend{})
	m2.Resize(120, 50)
	liveTurn(m2, "b", 4, 2)
	out = screen(m2)
	if strings.Contains(out, "tools ·") || strings.Count(out, "✓ read") != 3 || !strings.Contains(out, "× read") {
		t.Fatalf("a turn with a failed tool keeps its rows:\n%s", out)
	}
}

func TestAClickOnTheSummaryOpensTheTurnAndJKSkipTheFoldedRows(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 50)
	liveTurn(m, "a", 3, -1)
	m.Render()
	l := m.Layout()
	y := -1
	for i, ln := range strings.Split(screen(m), "\n") {
		if strings.Contains(ln, "▸ 3 tools") {
			y = i
		}
	}
	if y < 0 {
		t.Fatalf("no summary:\n%s", screen(m))
	}
	_ = l
	// J/K walk the visible items only: user, summary, answer, rule — never a hidden row
	pressRun(m, "tab")
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		pressRun(m, "K")
		if it, ok := m.list.CursorItem(); ok {
			seen[it.ID()] = true
		}
	}
	for id := range seen {
		if strings.HasPrefix(id, "t:") {
			t.Fatalf("the cursor landed on a folded row %s", id)
		}
	}
	click(m, 10, y)
	if out := screen(m); !strings.Contains(out, "▾ 3 tools") || strings.Count(out, "✓ read") != 3 {
		t.Fatalf("a click opens the turn:\n%s", out)
	}
}

func TestCopyingASummaryGivesItsLineAndTheSettingFoldsAndUnfolds(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 50)
	liveTurn(m, "a", 3, -1)
	var got string
	m.copier = clip.Copier{
		LookPath: func(string) (string, error) { return "/bin/wl-copy", nil },
		Run:      func(_ string, _ []string, in string) error { got = in; return nil },
	}
	m.Render()
	pressRun(m, "tab")
	for i := 0; i < 8 && !strings.Contains(got, "tools"); i++ {
		pressRun(m, "K")
		pressRun(m, "Y")
	}
	if got != "3 tools · read 3 · 3.0s" {
		t.Fatalf("copied %q", got)
	}

	m.SetFoldTurns(false)
	if out := screen(m); strings.Contains(out, "▸ 3 tools") || strings.Count(out, "✓ read") != 3 {
		t.Fatalf("folding off shows every row:\n%s", out)
	}
	m.SetFoldTurns(true)
	if out := screen(m); !strings.Contains(out, "▸ 3 tools") || strings.Contains(out, "✓ read") {
		t.Fatalf("folding on folds the turns already there:\n%s", out)
	}
}

func TestHistoryFoldsItsFinishedTurnsAndTheSettingIsInCreampisConfig(t *testing.T) {
	var msgs []string
	msgs = append(msgs, `{"role":"user","content":[{"type":"text","text":"go"}]}`)
	for i := 0; i < 3; i++ {
		msgs = append(msgs, fmt.Sprintf(`{"role":"assistant","content":[{"type":"toolCall","id":"x%d","name":"read","arguments":{"path":"a%d"}}]}`, i, i),
			fmt.Sprintf(`{"role":"toolResult","toolCallId":"x%d","content":[{"type":"text","text":"ok"}]}`, i))
	}
	msgs = append(msgs, `{"role":"assistant","content":[{"type":"text","text":"history answer"}]}`)
	be := &fakeBackend{respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_messages" {
			return rpc.Response{Success: true, Data: json.RawMessage(`{"messages":[` + strings.Join(msgs, ",") + `]}`)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{"model":{"id":"fake-1","provider":"fake"}}`)}, nil
	}}
	m := newModel(be)
	m.Resize(120, 40)
	run(m, m.Init())
	out := screen(m)
	if !strings.Contains(out, "▸ 3 tools · read 3") || !strings.Contains(out, "history answer") || strings.Contains(out, "✓ read") {
		t.Fatalf("history:\n%s", out)
	}

	path := t.TempDir() + "/config.json"
	off := false
	if err := config.Save(path, config.File{FoldTurns: &off}); err != nil {
		t.Fatal(err)
	}
	m2 := newModel(be)
	m2.loadConfigFrom(path)
	m2.Resize(120, 40)
	run(m2, m2.Init())
	if out := screen(m2); strings.Contains(out, "▸ 3 tools") || strings.Count(out, "✓ read") != 3 {
		t.Fatalf("foldTurns false in the config:\n%s", out)
	}
}
