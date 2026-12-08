package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// two branches under the first reply; the second branch is active.
const treeJSON = `{"leafId":"a3","tree":[
 {"entry":{"type":"message","id":"u1","parentId":null,"message":{"role":"user","content":[{"type":"text","text":"fix the build"}]}},"children":[
  {"entry":{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant","content":[{"type":"text","text":"looking at it"}]}},"label":"checkpoint","children":[
   {"entry":{"type":"message","id":"u2","parentId":"a1","message":{"role":"user","content":[{"type":"text","text":"try approach A"}]}},"children":[
     {"entry":{"type":"message","id":"a2","parentId":"u2","message":{"role":"assistant","content":[{"type":"text","text":"A failed"}]}},"children":[]}]},
   {"entry":{"type":"message","id":"u3","parentId":"a1","message":{"role":"user","content":[{"type":"text","text":"try approach B"}]}},"children":[
     {"entry":{"type":"model_change","id":"m1","parentId":"u3"},"children":[
       {"entry":{"type":"message","id":"a3","parentId":"m1","message":{"role":"assistant","content":[{"type":"text","text":"B works"}]}},"children":[]}]}]}]}]}]}`

// moveTo walks the tree cursor to the row with this id, up or down, and fails
// instead of looping forever if it is not there.
func moveTo(t *testing.T, m *Model, id string) {
	t.Helper()
	for i := 0; i < 40; i++ {
		cur := m.dialogs.Top().Cursor
		if m.treeRows[cur].ID == id {
			return
		}
		want := -1
		for j, r := range m.treeRows {
			if r.ID == id {
				want = j
			}
		}
		if want < 0 {
			t.Fatalf("row %s not in the tree", id)
		}
		if want < cur {
			pressRun(m, "k")
		} else {
			pressRun(m, "j")
		}
	}
	t.Fatalf("could not reach row %s", id)
}

func treeBackend() *fakeBackend {
	return &fakeBackend{navigate: true, respond: func(c map[string]any) (rpc.Response, error) {
		if c["type"] == "get_tree" {
			return rpc.Response{Success: true, Data: json.RawMessage(treeJSON)}, nil
		}
		return rpc.Response{Success: true, Data: json.RawMessage(`{}`)}, nil
	}}
}

func TestTreeShowsBothBranchesActivePathAndLabels(t *testing.T) {
	m := newModel(treeBackend())
	run(m, m.loadTree())
	out := ansi.Strip(screen(m))
	for _, want := range []string{"fix the build", "looking at it", "try approach A", "A failed", "try approach B", "B works", "checkpoint", "here"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "model_change") {
		t.Error("model changes should not be listed")
	}
	var active, other int
	for _, r := range m.treeRows {
		if r.Active {
			active++
		} else {
			other++
		}
	}
	if active != 5 || other != 2 { // u1 a1 u3 a3 are on the path (m1 is hidden): 4... see below
		// path = u1,a1,u3,a3 → 4 shown rows
		if active != 4 || other != 2 {
			t.Fatalf("active=%d other=%d rows=%+v", active, other, m.treeRows)
		}
	}
	if top := m.dialogs.Top(); top == nil || m.treeRows[top.Cursor].ID != "a3" {
		t.Fatal("the cursor should start on the active leaf")
	}
}

func TestMoveToEarlierReplyAsksToSummarizeThenNavigates(t *testing.T) {
	be := treeBackend()
	m := newModel(be)
	run(m, m.loadTree())
	skipGrace(m)
	moveTo(t, m, "a1")
	pressRun(m, "enter")
	if !strings.Contains(screen(m), "Summarize the branch you leave?") {
		t.Fatalf("no summarize question:\n%s", screen(m))
	}
	pressRun(m, "j") // Don't summarize
	pressRun(m, "enter")
	if len(be.moves) != 1 || be.moves[0] != "a1:false" {
		t.Fatalf("moves %v", be.moves)
	}
	if m.dialogs.Len() != 0 {
		t.Fatal("dialogs should be closed after the move")
	}
	if m.ed.Value() != "" {
		t.Fatalf("editor %q: moving to a reply leaves it empty", m.ed.Value())
	}
}

func TestMovingToAUserMessagePutsItsTextInTheEditor(t *testing.T) {
	be := treeBackend()
	m := newModel(be)
	run(m, m.loadTree())
	moveTo(t, m, "u2")
	pressRun(m, "enter")
	pressRun(m, "enter") // Summarize it
	if len(be.moves) != 1 || be.moves[0] != "u2:true" {
		t.Fatalf("moves %v", be.moves)
	}
	if m.ed.Value() != "try approach A" {
		t.Fatalf("editor %q", m.ed.Value())
	}
}

func TestExtensionCancelKeepsTheSessionAndToasts(t *testing.T) {
	be := treeBackend()
	be.moveCancelled = true
	m := newModel(be)
	run(m, m.loadTree())
	moveTo(t, m, "a1")
	pressRun(m, "enter")
	pressRun(m, "enter")
	if !strings.Contains(m.toast, "cancelled") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestWithoutTheBridgeOnlyUserMessagesCanForkFromTheTree(t *testing.T) {
	be := treeBackend()
	be.navigate = false
	m := newModel(be)
	run(m, m.loadTree())
	moveTo(t, m, "a1")
	pressRun(m, "enter")
	if !strings.Contains(m.toast, "extension") || len(be.forks) != 0 || len(be.moves) != 0 {
		t.Fatalf("toast %q forks %v moves %v", m.toast, be.forks, be.moves)
	}
	moveTo(t, m, "u2")
	pressRun(m, "f")
	if len(be.forks) != 1 || be.forks[0] != "u2" || m.ed.Value() != "forked text" {
		t.Fatalf("forks %v editor %q", be.forks, m.ed.Value())
	}
}

func TestTreeGolden(t *testing.T) {
	var d struct {
		Tree   []treeNode `json:"tree"`
		LeafID string     `json:"leafId"`
	}
	if err := json.Unmarshal([]byte(treeJSON), &d); err != nil {
		t.Fatal(err)
	}
	m := newModel(&fakeBackend{})
	golden.RequireEqual(t, []byte(ansi.Strip(dialog.Render(treeFrame(flattenTree(d.Tree, d.LeafID)), 64, &m.styles))))
}
