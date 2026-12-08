package app

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// SetSecrets gives the model the profile's vault and the syncer that keeps the running Pi current.
// Either may be nil (no bridge): the file still works, a change then applies after a restart.
func (m *Model) SetSecrets(v *secrets.Vault, s *secrets.Syncer) { m.sec.vault, m.sec.sync = v, s }

// openSecrets is /secrets: the profile's variable names (never values), with n to add one and Enter to open the file.
func (m *Model) openSecrets() tea.Cmd {
	v := m.sec.vault
	if v == nil {
		return m.showToast("secrets are not available in this session")
	}
	_, _, _ = v.Reload() // the file may have been edited
	f := dialog.Frame{Title: "Secrets · " + m.profileLabel(), Help: "n add · enter open the file in your editor · esc close"}
	names := v.Set().Names()
	for _, n := range names {
		f.Items = append(f.Items, dialog.Item{Label: n, Hint: "set"})
	}
	if len(names) == 0 {
		f.Items = append(f.Items, dialog.Item{Label: "no secrets yet · press n to add one", Header: true})
	}
	f.Foot = "values are never shown here · the file is private (mode 600) and plain text"
	m.picker = "secrets"
	m.OpenDialog(f)
	return nil
}

func (m *Model) profileLabel() string {
	if m.profile == "" {
		return "default"
	}
	return m.profile
}

// secretsKey handles the dialog's own letters.
func (m *Model) secretsKey(k string) (tea.Cmd, bool) {
	switch k {
	case "n":
		return m.askSecretName(), true
	case "e", "o":
		return m.openSecretsFile(), true
	}
	return nil, false
}

// askSecretName asks which variable to add, then opens the masked field for its value.
func (m *Model) askSecretName() tea.Cmd {
	m.picker = ""
	m.closeDialog()
	m.followUp = "setinput"
	m.set.input = func(text string) tea.Cmd { return m.addSecret(strings.ToUpper(strings.TrimSpace(text))) }
	m.OpenDialog(dialog.Frame{
		Title: "Add a secret", Input: true, Placeholder: "NAME, for example REPLICATE_API_TOKEN",
		Help: "enter next: you type the value in a private field · esc cancel",
	})
	return nil
}

// addSecret opens the field for a variable the user named.
func (m *Model) addSecret(name string) tea.Cmd {
	if err := secrets.ValidRequestName(name); err != nil {
		return m.showToastKind(err.Error(), "warning")
	}
	if m.sec.sq != nil {
		return m.showToastKind("a secret is already being entered", "warning")
	}
	req := &secretReq{name: name, reason: "you are adding it", ctx: context.Background(), noticed: true}
	req.local = func(value string, ok bool) tea.Cmd {
		if !ok {
			return m.showToast("nothing was saved")
		}
		return m.saveSecret(name, value)
	}
	m.sec.sq = req
	m.secretOpen()
	return nil
}

// secretSavedMsg is the result of saving a secret the user added.
type secretSavedMsg struct {
	name    string
	err     error
	applied bool
}

// saveSecret writes the value and, when Pi is connected, sends the new set; off the UI goroutine.
func (m *Model) saveSecret(name, value string) tea.Cmd {
	v, sy := m.sec.vault, m.sec.sync
	return func() tea.Msg {
		if v == nil {
			return secretSavedMsg{name: name, err: errNoSecrets}
		}
		if err := v.Put(name, value); err != nil {
			return secretSavedMsg{name: name, err: err}
		}
		if sy == nil {
			return secretSavedMsg{name: name}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return secretSavedMsg{name: name, applied: sy.Sync(ctx) == nil}
	}
}

type secretsError string

func (e secretsError) Error() string { return string(e) }

const errNoSecrets = secretsError("secrets are not available in this session")

func (m *Model) secretSaved(msg secretSavedMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		return m.showToastKind("could not save "+msg.name+": "+msg.err.Error(), "warning")
	case msg.applied:
		return m.showToast(msg.name + " saved · the agent's next command has it")
	default:
		return m.showToast(msg.name + " saved · it applies after the session restarts (Pi is not connected to creampi)")
	}
}

// scrub hides the values of the profile's secrets in text creampi is about to show, keep or log.
func (m *Model) scrub(s string) string {
	if m.sec.vault == nil {
		return s
	}
	return m.sec.vault.Redactor().Text(s)
}

func (m *Model) scrubBytes(b []byte) []byte {
	if m.sec.vault == nil {
		return b
	}
	return m.sec.vault.Redactor().Bytes(b)
}

func (m *Model) scrubLines(in []string) []string {
	if m.sec.vault == nil || m.sec.vault.Redactor().Empty() {
		return in
	}
	out := make([]string, len(in))
	for i, l := range in {
		out[i] = m.scrub(l)
	}
	return out
}
