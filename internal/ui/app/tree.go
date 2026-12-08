package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// treeRow is one visible entry of the session tree.
type treeRow struct {
	ID     string
	Parent string
	Depth  int
	Kind   string // user, assistant, tool, compaction, summary, note
	Text   string // preview (full text for user messages)
	Label  string
	Active bool // on the path from the root to the current leaf
	Leaf   bool
}

type treeMsg struct {
	rows []treeRow
	err  string
}

type treeNode struct {
	Entry struct {
		Type    string `json:"type"`
		ID      string `json:"id"`
		Parent  string `json:"parentId"`
		Summary string `json:"summary"`
		Message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		CustomType string          `json:"customType"`
		Content    json.RawMessage `json:"content"`
	} `json:"entry"`
	Children []treeNode `json:"children"`
	Label    string     `json:"label"`
}

// flattenTree lists the visible entries in tree order with their depth and
// whether they are on the active path. Entries that carry no conversation
// (model changes, labels, thinking changes) are skipped and their children
// attach to the nearest shown ancestor's depth.
func flattenTree(nodes []treeNode, leafID string) []treeRow {
	parent := map[string]string{}
	var walk func(ns []treeNode)
	walk = func(ns []treeNode) {
		for _, n := range ns {
			parent[n.Entry.ID] = n.Entry.Parent
			walk(n.Children)
		}
	}
	walk(nodes)
	active := map[string]bool{}
	for id := leafID; id != ""; id = parent[id] {
		if active[id] {
			break
		}
		active[id] = true
	}
	var rows []treeRow
	var emit func(ns []treeNode, depth int)
	emit = func(ns []treeNode, depth int) {
		for _, n := range ns {
			row, ok := rowFor(n)
			next := depth
			if ok {
				row.Depth, row.Active, row.Leaf = depth, active[n.Entry.ID], n.Entry.ID == leafID
				rows = append(rows, row)
				// a single child continues the line; branching indents
				if len(n.Children) > 1 {
					next = depth + 1
				}
			} else if len(n.Children) > 1 {
				next = depth + 1
			}
			emit(n.Children, next)
		}
	}
	emit(nodes, 0)
	return rows
}

func rowFor(n treeNode) (treeRow, bool) {
	e := n.Entry
	r := treeRow{ID: e.ID, Parent: e.Parent, Label: n.Label}
	switch e.Type {
	case "message":
		text := oneLine(textOf(e.Message.Content))
		switch e.Message.Role {
		case "user":
			r.Kind, r.Text = "user", textOf(e.Message.Content)
		case "assistant":
			r.Kind = "assistant"
			r.Text = text
			if text == "" {
				r.Kind, r.Text = "tool", toolSummary(e.Message.Content)
			}
		case "toolResult":
			return r, false
		case "bashExecution":
			r.Kind, r.Text = "tool", "shell command"
		default:
			return r, false
		}
	case "compaction":
		r.Kind, r.Text = "compaction", oneLine(e.Summary)
	case "branch_summary":
		r.Kind, r.Text = "summary", oneLine(e.Summary)
	case "custom_message":
		r.Kind, r.Text = "note", e.CustomType+": "+oneLine(textOf(e.Content))
	default:
		return r, false
	}
	return r, true
}

func toolSummary(raw json.RawMessage) string {
	var names []string
	for _, b := range blocksOf(raw) {
		if b.Type == "toolCall" {
			names = append(names, b.Name)
		}
	}
	if len(names) == 0 {
		return "(empty)"
	}
	return strings.Join(names, ", ")
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 70 {
		s = string(r[:69]) + "…"
	}
	return s
}

func (m *Model) loadTree() tea.Cmd {
	if m.be == nil {
		return nil
	}
	be := m.be
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "get_tree"})
		if err != nil {
			return treeMsg{err: err.Error()}
		}
		var d struct {
			Tree   []treeNode `json:"tree"`
			LeafID string     `json:"leafId"`
		}
		if json.Unmarshal(r.Data, &d) != nil {
			return treeMsg{err: "bad tree"}
		}
		return treeMsg{rows: flattenTree(d.Tree, d.LeafID)}
	}
}

func treeFrame(rows []treeRow) dialog.Frame {
	f := dialog.Frame{Title: "Session tree", Help: "enter move here · f fork · esc close"}
	for i, r := range rows {
		mark := "  "
		switch {
		case r.Leaf:
			mark = "● "
		case r.Active:
			mark = "│ "
		}
		pad := strings.Repeat("  ", min(r.Depth, 6))
		label := fmt.Sprintf("%s%s%s %s", mark, pad, r.Kind, r.Text)
		hint := r.Label
		if r.Leaf {
			hint = strings.TrimSpace("here " + hint)
		}
		f.Items = append(f.Items, dialog.Item{Label: label, Hint: hint})
		if r.Leaf {
			f.Cursor = i
		}
	}
	return f
}

func (m *Model) openTree(rows []treeRow) {
	m.treeRows = rows
	m.picker = "tree"
	m.palette = false
	m.OpenDialog(treeFrame(rows))
}

func (m *Model) selectedTreeRow() (treeRow, bool) {
	top := m.dialogs.Top()
	if top == nil || top.Cursor < 0 || top.Cursor >= len(m.treeRows) {
		return treeRow{}, false
	}
	return m.treeRows[top.Cursor], true
}

// treeEnter handles Enter in the tree. With the bridge it asks whether to
// summarise the branch being left; without it only user messages can be forked.
func (m *Model) treeEnter() tea.Cmd {
	row, ok := m.selectedTreeRow()
	if !ok {
		return nil
	}
	if row.Leaf {
		return m.showToast("already here")
	}
	if !m.be.CanNavigate() {
		if row.Kind == "user" {
			return m.treeFork(row)
		}
		return m.showToast("in-place moves need the creampi extension; pick a user message to fork")
	}
	m.treeTarget = row
	m.picker = "treesum"
	m.OpenDialog(dialog.Frame{
		Title: "Summarize the branch you leave?",
		Items: []dialog.Item{{Label: "Summarize it"}, {Label: "Don't summarize"}},
		Help:  "enter choose · esc back",
	})
	return nil
}

func (m *Model) treeFork(row treeRow) tea.Cmd {
	m.picker = ""
	m.dialogs.Close()
	m.dialogs.Close()
	be := m.be
	id := row.ID
	return func() tea.Msg {
		text, err := be.Fork(context.Background(), id)
		return sessionActMsg{what: "fork", err: err, editor: text}
	}
}

func (m *Model) treeNavigate() tea.Cmd {
	top := m.dialogs.Top()
	summarize := top != nil && top.Cursor == 0
	row := m.treeTarget
	m.picker = ""
	m.closeDialog() // the summarize question
	m.closeDialog() // the tree
	be := m.be
	return func() tea.Msg {
		cancelled, err := be.Navigate(context.Background(), row.ID, summarize)
		if err == nil && cancelled {
			err = fmt.Errorf("an extension cancelled the move")
		}
		editor := ""
		if row.Kind == "user" {
			editor = row.Text
		}
		return sessionActMsg{what: "move", err: err, editor: editor}
	}
}
