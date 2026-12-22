package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// `/update pi` updates Pi itself. It is a confirmed, visible command: creampi shows `pi update --self`, asks,
// refuses while anything is using Pi's installation, stops Pi the way a quit does, runs the command with its output
// shown live, and starts Pi again on the same session whether the update worked or not. The command is run with
// the `pi` the runner resolved for this profile and with creampi's own environment, which never holds the bridge's
// address or token.

// piUpdate is the state of an update in progress.
type piUpdate struct {
	active bool
	from   string // the version before
}

type piPausedMsg struct{}

type piResumedMsg struct {
	err    error
	answer []string // what the update command said
	failed bool
}

// updatePi is /update pi.
func (m *Model) updatePi() tea.Cmd {
	switch {
	case m.ownExts != nil:
		return m.showToast(ownUpdateText)
	case m.be == nil || m.piPath == "":
		return m.showToast("updating Pi needs a running Pi session")
	case m.upi.active:
		return m.showToast("Pi is already being updated")
	case m.working:
		return m.showToast("wait until the turn ends, then run /update pi again")
	}
	if running, _ := m.subCounts(); running > 0 {
		return m.showToast("a subagent is still running: wait for it to finish, then run /update pi again")
	}
	if name := m.piShellRunning(); name != "" {
		return m.showToast("an agent is still running in the shell session " + name + ": end it, then run /update pi again")
	}
	if m.pkg.run != nil && !m.pkgFinished() {
		return m.showToast("a package command is still running: wait for it to finish")
	}
	note := []string{
		"This runs:  pi update --self",
		"with:  " + m.piPath,
		"",
		"Pi is stopped first (as when you quit), updated, and started again on this session whether the update works or not.",
		"Nothing is updated until you choose Update.",
	}
	if m.piNewer != "" {
		note = append([]string{fmt.Sprintf("Pi %s is available (this is %s).", m.piNewer, orDefault(m.piHave, "unknown")), ""}, note...)
	}
	m.palette = false
	m.picker = "piupdate"
	m.OpenDialog(dialog.Frame{Title: "Update Pi?", Items: []dialog.Item{{Label: "Cancel"}, {Label: "Update"}}, Preview: note, Help: "enter choose · esc cancel"})
	return nil
}

// piShellRunning is the name of a running shell session that runs pi itself (or one of its launchers), which uses
// the installation about to be replaced; "" when there is none.
func (m *Model) piShellRunning() string {
	if m.sh.mgr == nil {
		return ""
	}
	for _, in := range m.sh.mgr.List() {
		if in.State != shell.Running {
			continue
		}
		fields := strings.Fields(in.Command)
		if len(fields) == 0 {
			continue
		}
		prog := filepath.Base(fields[0])
		if prog == "pi" || strings.HasPrefix(prog, "pi-") {
			return in.Name
		}
	}
	return ""
}

// piUpdateChosen is Enter on the confirmation.
func (m *Model) piUpdateChosen() tea.Cmd {
	top := m.dialogs.Top()
	if top == nil {
		return nil
	}
	cur := top.Cursor
	m.picker = ""
	m.closeDialog()
	if cur != 1 {
		return nil // declined: nothing runs and Pi keeps running
	}
	m.upi = piUpdate{active: true, from: m.piHave}
	be, send := m.be, m.send
	return func() tea.Msg {
		be.PausePi(func() {
			if send != nil {
				send(savingMsg{})
			}
		})
		return piPausedMsg{}
	}
}

// piPaused starts the update command, with its output in the window package installs use.
func (m *Model) piPaused() tea.Cmd {
	op := packages.Op{Verb: "update", Self: true}
	r, err := m.startPkgProcess(op)
	if err != nil {
		return m.piUpdateEnded(piResumedMsgFor(nil, true, "could not start: "+err.Error()))
	}
	m.pkg.run, m.pkg.log, m.pkg.status, m.pkg.logOpen = r, []string{"$ " + op.Label()}, "running", true
	m.openPkgLog()
	return waitPkg(r)
}

func piResumedMsgFor(err error, failed bool, answer ...string) piResumedMsg {
	return piResumedMsg{err: err, failed: failed, answer: answer}
}

// piUpdateDone is the end of the command: Pi is started again whatever happened.
func (m *Model) piUpdateDone(msg pkgDoneMsg) tea.Cmd {
	failed := msg.err != nil
	m.pkg.status = "done"
	if failed {
		m.pkg.status = "failed: " + msg.err.Error()
	}
	m.pkg.log = append(m.pkg.log, "", "starting Pi again on the same session…")
	m.refreshPkgLog()
	var answer []string
	for _, ln := range m.pkg.log[1:] {
		if t := strings.TrimSpace(ln); t != "" && !strings.HasPrefix(t, "starting Pi again") {
			answer = append(answer, t)
		}
	}
	if len(answer) > 6 {
		answer = answer[len(answer)-6:]
	}
	return m.piUpdateEnded(piResumedMsgFor(msg.err, failed, answer...))
}

// piUpdateEnded starts Pi again.
func (m *Model) piUpdateEnded(res piResumedMsg) tea.Cmd {
	be := m.be
	return func() tea.Msg {
		if err := be.ResumePi(context.Background()); err != nil {
			res.err, res.failed = err, true
			res.answer = append(res.answer, "Pi did not start again: "+err.Error())
		}
		return res
	}
}

// piResumed runs when Pi is back: the transcript is read again, the version is looked up again, and Pi's own answer is
// shown as it was written.
func (m *Model) piResumed(msg piResumedMsg) tea.Cmd {
	m.upi.active = false
	m.saving = false
	if m.pkg.logOpen {
		m.closePkgLog()
	}
	text := "Pi was updated, and started again on the same session."
	level := "info"
	if msg.failed {
		text = "Pi was not updated. It was started again on the same session."
		level = "warning"
	}
	if msg.err != nil && strings.Contains(strings.Join(msg.answer, " "), "did not start again") {
		m.crash = &CrashInfo{Err: msg.err}
		text = "Pi was stopped for its update and could not be started again: ctrl+r tries again."
		level = "error"
	} else {
		m.crash, m.working = nil, false
		m.rebuilding = true
	}
	if len(msg.answer) > 0 {
		text += " Pi said: " + strings.Join(msg.answer, " · ")
	}
	if low := strings.ToLower(strings.Join(msg.answer, " ")); msg.failed && (strings.Contains(low, "unknown option") || strings.Contains(low, "unknown argument") || strings.Contains(low, "unrecognized")) {
		text += " This Pi does not know `--self`: run `pi update` in a terminal."
	}
	cmds := []tea.Cmd{m.announce(level, text), m.checkPiVersion()}
	if level == "info" { // asked for: say how it went, not only in the notifications
		cmds = append(cmds, m.showToast(text))
	}
	if m.crash == nil {
		cmds = append(cmds, m.loadHistory(), m.loadFacts())
	}
	return tea.Batch(cmds...)
}

// envWithoutBridge is the environment for a command that is not Pi: creampi's own, without the bridge's address
// and token, which only the Pi that creampi starts is given.
func envWithoutBridge(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "CREAMPI_SOCK=") || strings.HasPrefix(kv, "CREAMPI_TOKEN=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

var _ = os.Environ
