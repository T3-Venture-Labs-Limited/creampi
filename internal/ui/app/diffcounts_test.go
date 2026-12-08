package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/gitdiff"
)

// countsModel is a conversation on branch dev-152 with the given counts known.
func countsModel(w, h int, st *gitdiff.Stat) *Model {
	m := newModel(&fakeBackend{})
	m.Resize(w, h)
	m.cwd, m.branch = "/home/u/work/acme", "dev-152"
	conversation(m, 3)
	if st != nil {
		m.ds.cwd, m.ds.stat, m.ds.known = m.cwd, *st, true
	}
	return m
}

func TestBranchDiffCountsGoldens(t *testing.T) {
	scenarios := map[string]*gitdiff.Stat{
		"feature":  {Added: 20900, Removed: 518},
		"small":    {Added: 3, Removed: 0},
		"clean":    {},
		"unknown":  nil,
		"thousand": {Added: 1000, Removed: 12},
	}
	for name, st := range scenarios {
		for _, sz := range [][2]int{{160, 50}, {100, 30}, {60, 15}} {
			t.Run(fmt.Sprintf("%s-%dx%d", name, sz[0], sz[1]), func(t *testing.T) {
				m := countsModel(sz[0], sz[1], st)
				out := screen(m)
				assertFits(t, m, sz[0], sz[1])
				want := m.diffText()
				switch name {
				case "feature":
					if want != "+20.9k −518" {
						t.Fatalf("counts %q", want)
					}
				case "clean", "unknown":
					if strings.Contains(out, "+") && strings.Contains(out, "−") && want != "" {
						t.Fatalf("nothing should show: %q", want)
					}
				}
				golden.RequireEqual(t, []byte(out))
			})
		}
	}
}

func TestTheCountsFollowTheBranchNameOnTheModeLineAndAreDroppedBeforeIt(t *testing.T) {
	m := countsModel(100, 30, &gitdiff.Stat{Added: 20900, Removed: 518})
	rows := strings.Split(screen(m), "\n")
	if line := rows[len(rows)-1]; !strings.Contains(line, "⎇ dev-152") || !strings.Contains(line, "+20.9k −518") {
		t.Errorf("mode line: %q", line)
	}
	// the header no longer repeats the branch, the counts or the context use
	if hdr := rows[0]; strings.Contains(hdr, "dev-152") || strings.Contains(hdr, "+20.9k") || strings.Contains(hdr, "%") {
		t.Errorf("header repeats the mode line: %q", hdr)
	}
	m.Resize(60, 15)
	// the mode line also drops them before the branch
	for w := 60; w >= 40; w -= 4 {
		m.w = w
		segs, _ := m.modeSegments()
		line := m.modeLine(m.Layout().ModeLine)
		_ = segs
		if strings.Contains(line, "dev-152") {
			continue
		}
		if strings.Contains(line, "+20.9k") {
			t.Errorf("width %d: the counts stayed after the branch went", w)
		}
	}
}

func TestLastTurnListsTheFilesTheToolsEditedAndWrote(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 30)
	m.cwd = t.TempDir()
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"earlier turn"}]}}`))
	// an edit from an earlier turn, which must not count
	m.Update(ev("tool_execution_start", `{"toolCallId":"old","toolName":"edit","args":{"path":"old.ts","edits":[{"oldText":"a","newText":"b"}]}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"old","toolName":"edit","result":{"content":[{"type":"text","text":"ok"}]}}`))
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"edit x twice and write y"}]}}`))
	edit := func(id, old, new string) {
		m.Update(ev("tool_execution_start", fmt.Sprintf(`{"toolCallId":%q,"toolName":"edit","args":{"path":"x.ts","edits":[{"oldText":%q,"newText":%q}]}}`, id, old, new)))
		m.Update(ev("tool_execution_end", fmt.Sprintf(`{"toolCallId":%q,"toolName":"edit","result":{"content":[{"type":"text","text":"ok"}]}}`, id)))
	}
	edit("e1", "alpha", "ALPHA")
	edit("e2", "beta\ngamma", "beta\ngamma\ndelta")
	m.Update(ev("tool_execution_start", `{"toolCallId":"w1","toolName":"write","args":{"path":"y.ts","content":"one\ntwo\nthree\n"}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"w1","toolName":"write","result":{"content":[{"type":"text","text":"ok"}]}}`))
	// a failed edit changed nothing
	m.Update(ev("tool_execution_start", `{"toolCallId":"bad","toolName":"edit","args":{"path":"z.ts","edits":[{"oldText":"q","newText":"r"}]}}`))
	m.Update(ev("tool_execution_end", `{"toolCallId":"bad","toolName":"edit","isError":true,"result":{"content":[{"type":"text","text":"no match"}]}}`))

	run(m, m.openDiff())
	m.Render()
	if m.dv.scope != dvLast {
		t.Fatalf("scope %d", m.dv.scope)
	}
	fs := m.dv.lists[dvLast].files
	if len(fs) != 2 || fs[0].path != "x.ts" || fs[1].path != "y.ts" {
		t.Fatalf("Last turn files = %+v", fs)
	}
	if fs[0].added != 2 || fs[0].removed != 1 { // alpha→ALPHA is +1 −1, then delta is added: +1
		t.Errorf("x.ts counts +%d −%d, want +2 −1 from its two edits", fs[0].added, fs[0].removed)
	}
	if fs[1].added != 3 || fs[1].removed != 0 {
		t.Errorf("y.ts counts +%d −%d", fs[1].added, fs[1].removed)
	}
	out := screen(m)
	for _, want := range []string{"x.ts", "y.ts", "ALPHA", "delta"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing from the Last turn tab:\n%s", want, out)
		}
	}
	if strings.Contains(out, "old.ts") || strings.Contains(out, "z.ts") {
		t.Errorf("an earlier turn's or a failed edit shows:\n%s", out)
	}
	pressRun(m, "J")
	if !strings.Contains(screen(m), "one") || !strings.Contains(screen(m), "new file") && !strings.Contains(screen(m), "three") {
		t.Errorf("y.ts's lines are not showing:\n%s", screen(m))
	}
}
