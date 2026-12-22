package app

import (
	"bytes"
	"encoding/json"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/snapshot"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/diffview"
)

// Diffs of what shell commands change (package snapshot does the looking).
//
// The state "before" a command is the state after the last tool, or the one taken when the run began: taking it when the
// command starts would be too late, because Pi runs the command the moment it says so. A repository the session has not
// touched yet is looked at as soon as the model has written the command that names it, which is before it runs.
//
// What is shown is what changed while the command ran. Another program that writes to the same repository at that moment
// is not told apart.

// SetSnapshots switches the diffs of shell commands on.
func (m *Model) SetSnapshots(t *snapshot.Tracker) { m.snap = t }

type shellChangesMsg struct {
	callID  string
	changes []snapshot.Change
}

// readOnlyTools never change a file, so nothing is looked at after them.
var readOnlyTools = map[string]bool{
	"read": true, "grep": true, "find": true, "ls": true, "ffgrep": true, "fffind": true, "ast_grep_search": true, "ast_grep_outline": true,
	"web_search": true, "web_fetch": true, "web_research": true, "memory_search": true, "memory_read": true, "tool_search": true,
	"lsp_navigation": true, "lens_diagnostics": true, "request_secret": true, "session_search": true, "session_query": true,
}

func (m *Model) snapEvent(rec rpc.Record) tea.Cmd {
	if m.snap == nil {
		return nil
	}
	switch rec.Type {
	case "agent_start":
		m.editPaths = nil
		m.snap.Watch(m.cwd)
		m.snap.Refresh() // what you changed between two prompts is not the agent's
	case "message_update":
		if !bytes.Contains(rec.Raw, []byte(`"toolcall_end"`)) {
			return nil
		}
		var e struct {
			Ev struct {
				Type string        `json:"type"`
				Call toolCallBlock `json:"toolCall"`
			} `json:"assistantMessageEvent"`
		}
		if json.Unmarshal(rec.Raw, &e) == nil && e.Ev.Type == "toolcall_end" {
			m.snapCall(e.Ev.Call.Name, e.Ev.Call.Arguments)
		}
	case "tool_execution_start":
		var e struct {
			Name string          `json:"toolName"`
			Args json.RawMessage `json:"args"`
		}
		if json.Unmarshal(rec.Raw, &e) == nil {
			m.snapCall(e.Name, e.Args) // a call made by another tool was never streamed
		}
	case "tool_execution_end":
		var e struct {
			CallID string `json:"toolCallId"`
			Name   string `json:"toolName"`
		}
		if json.Unmarshal(rec.Raw, &e) != nil || readOnlyTools[e.Name] {
			return nil
		}
		if e.Name == "edit" || e.Name == "write" {
			if len(m.openTools) == 0 { // nothing else is running: take the edit into the state
				m.editPaths = nil
				m.snap.Refresh()
			}
			return nil
		}
		got := m.snap.Collect(m.editPaths)
		if len(m.openTools) == 0 {
			m.editPaths = nil
		}
		id := e.CallID
		return func() tea.Msg { return shellChangesMsg{callID: id, changes: <-got} }
	}
	return nil
}

// snapCall gets ready for a call the model has just written.
func (m *Model) snapCall(name string, args json.RawMessage) {
	switch name {
	case "edit", "write":
		if p := pathArg(args); p != "" {
			m.editPaths = append(m.editPaths, m.absPath(p))
		}
	case "bash":
		var a struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(args, &a) == nil && a.Command != "" {
			m.snap.Watch(append(snapshot.Dirs(a.Command, m.cwd, m.homeDir()), m.cwd)...)
		}
	}
}

func (m *Model) shellChanged(msg shellChangesMsg) tea.Cmd {
	if len(msg.changes) == 0 {
		return nil
	}
	var files []chat.EditedFile
	for _, c := range msg.changes {
		f := chat.EditedFile{Path: m.asOpened(c.Path), New: c.Created, Deleted: c.Deleted}
		if c.Opaque {
			f.Note = "binary or large"
		} else {
			f.Lines = diffview.FromContents(m.scrub(c.Old), m.scrub(c.New)) // a secret's value never reaches the screen
		}
		files = append(files, f)
	}
	if m.shellFiles == nil {
		m.shellFiles = map[string][]chat.EditedFile{}
	}
	m.shellFiles[msg.callID] = files
	m.list.NoteChanges(msg.callID, files)
	if !m.working { // the run ended before the answer came: the turn is folded already
		m.foldTurns()
	}
	return nil
}

// asOpened is a path with links resolved, as the working folder is written: started in a folder reached through a link, the
// agent's own edits name files by the link, and one file must have one name.
func (m *Model) asOpened(p string) string {
	real, err := filepath.EvalSymlinks(m.cwd)
	if err != nil || real == m.cwd {
		return p
	}
	if rel, err := filepath.Rel(real, p); err == nil && filepath.IsLocal(rel) {
		return filepath.Join(m.cwd, rel)
	}
	return p
}

// keepShellFiles gives rows made from the session file the changes seen when their calls ran. The file does not hold them,
// so they last as long as creampi does.
func (m *Model) keepShellFiles(items []chat.Item) {
	if len(m.shellFiles) == 0 {
		return
	}
	for _, it := range items {
		if r, ok := it.(*chat.ToolRow); ok {
			if f := m.shellFiles[r.CallID]; f != nil {
				r.SetChanges(f)
			}
		}
	}
}
