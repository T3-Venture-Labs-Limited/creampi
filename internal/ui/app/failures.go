package app

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
)

// Failures that happen while the session runs become notifications: a failed subagent run, a model error
// Pi gave up on (modelerr.go) and an extension that throws. Only live events announce; history never does.

// subFail is what was announced for a run.
type subFail struct {
	text  string
	known bool // the entry carries the error
}

// subFailed announces a failed subagent run once. key identifies the run (its run id, else its session file); with no
// key every report is a new failure. A later report that knows the error the first did not moves the run to the entry
// with the error, without a second toast.
func (m *Model) subFailed(key, agent, errText string) {
	if agent == "" {
		agent = "a"
	}
	text := agent + " subagent failed"
	if line := errFirstLine(errText, 200); line != "" {
		text += ": " + line
		if _, hint := classify(errText); hint != "" {
			text += " — " + hint
		}
	}
	text = cleanNotice(m.scrub(text))
	known := errFirstLine(errText, 200) != ""
	if key != "" {
		if m.subs.failed == nil {
			m.subs.failed = map[string]subFail{}
		}
		if old, seen := m.subs.failed[key]; seen {
			if known && !old.known {
				m.moveNotification("error", old.text, text)
				m.subs.failed[key] = subFail{text, true}
			}
			return
		}
		m.subs.failed[key] = subFail{text, known}
	}
	m.later = append(m.later, m.announce("error", text), m.desktop("creampi: subagent failed", text))
}

// moveNotification takes one count off the entry with old text (removing it at zero) and adds one to the entry with
// new text, creating it if needed. No toast: the failure was already shown.
func (m *Model) moveNotification(level, old, new string) {
	for i, n := range m.ntf.list {
		if n.level == level && n.text == old {
			if n.count > 1 {
				m.ntf.list[i].count--
			} else {
				m.ntf.list = append(m.ntf.list[:i:i], m.ntf.list[i+1:]...)
			}
			break
		}
	}
	m.addNotification(level, new)
}

// subNoticeFailures announces the failed runs a live pi-subagents completion message names, displayed or not.
func (m *Model) subNoticeFailures(msg piMessage) {
	if msg.Role != "custom" || (msg.CustomType != "subagent-notify" && msg.CustomType != "subagent-incremental-child-notify") {
		return
	}
	if msg.Timestamp != 0 { // the same message can arrive again (a replay); it is one report
		id := customID(msg)
		if m.subs.notices[id] {
			return
		}
		if m.subs.notices == nil {
			m.subs.notices = map[string]bool{}
		}
		m.subs.notices[id] = true
	}
	text := textOf(msg.Content)
	fs := subagents.ParseNotice(text)
	if len(fs) == 0 && detailsFailed(msg.Details) { // a pi-subagents that sends a status field
		var d struct {
			Agent string `json:"agent"`
			RunID string `json:"runId"`
			Error string `json:"error"`
		}
		_ = json.Unmarshal(msg.Details, &d)
		fs = []subagents.Failure{{Key: d.RunID, Agent: d.Agent, Err: firstNonEmpty(d.Error, text)}}
	}
	for _, f := range fs {
		m.subFailed(f.Key, f.Agent, f.Err)
	}
}

// subSnapshotFailures announces a top-level run that was seen going and is now failed. Children are not used: their
// ids are workflow keys or step numbers, not run ids.
func (m *Model) subSnapshotFailures(snap subagents.Snapshot) {
	if m.subs.lastState == nil {
		m.subs.lastState = map[string]string{}
	}
	for _, r := range snap.Runs {
		if r.ID == "" {
			continue
		}
		before, seen := m.subs.lastState[r.ID]
		m.subs.lastState[r.ID] = r.State
		if r.State == "failed" && seen && before != "failed" && before != "done" && before != "stopped" {
			m.subFailed(r.ID, r.Label, "")
		}
	}
}

// subToolFailures announces the children of a foreground subagent call that ended with an error.
func (m *Model) subToolFailures(name string, details json.RawMessage) {
	if name != "subagent" || len(details) == 0 {
		return
	}
	var d struct {
		Mode    string `json:"mode"`
		RunID   string `json:"runId"`
		AsyncID string `json:"asyncId"`
		Results []struct {
			Index       int    `json:"index"`
			Agent       string `json:"agent"`
			ExitCode    int    `json:"exitCode"`
			Error       string `json:"error"`
			Detached    bool   `json:"detached"`
			Interrupted bool   `json:"interrupted"`
			Stopped     bool   `json:"stopped"`
			SessionFile string `json:"sessionFile"`
		} `json:"results"`
	}
	if json.Unmarshal(details, &d) != nil || d.Mode == "management" || d.AsyncID != "" {
		return // a background launch reports its end in a completion message
	}
	for _, r := range d.Results {
		if r.Detached || r.Interrupted || r.Stopped || (r.Error == "" && r.ExitCode <= 0) {
			continue
		}
		key := r.SessionFile // a detached foreground run's later message names its session file
		if key == "" && d.RunID != "" {
			key = d.RunID + "#" + strconv.Itoa(r.Index)
		}
		m.subFailed(key, r.Agent, r.Error)
	}
}

// detailsFailed reads a status field: details.status or details.state saying failed, or details.ok false.
func detailsFailed(details json.RawMessage) bool {
	if len(details) == 0 {
		return false
	}
	var d struct {
		Status string `json:"status"`
		State  string `json:"state"`
		OK     *bool  `json:"ok"`
	}
	if json.Unmarshal(details, &d) != nil {
		return false
	}
	st := firstNonEmpty(d.Status, d.State)
	return st != "" && subagents.NormState(st) == "failed" || d.OK != nil && !*d.OK
}

// extErrorNotice announces an extension that threw, once per extension per session.
func (m *Model) extErrorNotice(raw json.RawMessage) tea.Cmd {
	var e struct {
		Path  string `json:"extensionPath"`
		Event string `json:"event"`
		Err   string `json:"error"`
	}
	if json.Unmarshal(raw, &e) != nil || e.Path == "" || m.extWarned[e.Path] {
		return nil
	}
	m.extWarned[e.Path] = true
	text := "extension " + m.extName(e.Path) + " failed"
	if e.Event != "" {
		text += " (" + e.Event + ")"
	}
	if line := errFirstLine(e.Err, 200); line != "" {
		text += ": " + line
	}
	return m.announce("warning", text)
}

// extName is how an extension is called in a notice: the name creampi lists it under, else the folder of an index
// file, else the file's name.
func (m *Model) extName(path string) string {
	for _, e := range m.exts {
		if e.Path != "" && (path == e.Path || strings.HasPrefix(path, strings.TrimSuffix(e.Path, "/")+"/")) && e.Name != "" {
			return e.Name
		}
	}
	base := filepath.Base(path)
	if strings.HasPrefix(base, "index.") {
		dir := filepath.Dir(path)
		for _, skip := range []string{"src", "dist", "lib", "pi-extension", "extension", "extensions"} {
			if filepath.Base(dir) == skip {
				dir = filepath.Dir(dir)
				break
			}
		}
		return filepath.Base(dir)
	}
	return base
}
