package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/bridge"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

// The sign-in window (/login, /logout): Pi's own sign-in flows run inside creampi. The steps come
// from the companion extension as bridge events; a typed key or code goes back once and is never
// shown, logged or kept beyond the prompt it answers. Without the extension (or on a Pi that does
// not offer the internals) the window gives way to an explanation and the old hand-over to plain pi.

type loginStage int

const (
	lsLoading   loginStage = iota // waiting for the provider list
	lsProviders                   // the list
	lsMethod                      // subscription or API key
	lsRunning                     // a flow is running
	lsFailed                      // the flow failed
	lsConfirm                     // really sign out?
)

type loginOpt struct{ id, label string }

type loginPrompt struct {
	id, typ, message, placeholder string
	options                       []loginOpt
	input                         []rune
	sel                           int
}

type loginWin struct {
	kind  string // "login" or "logout"
	stage loginStage
	provs []AuthProvider
	// cursor indexes the selectable (provider) rows of the list
	cursor, scroll int
	direct         string // a provider named on the command line, handled when the list arrives
	err            string // why the list or a flow failed
	notice         string // a line under the list ("it comes from the environment")
	gen            int

	prov      AuthProvider
	method    string
	methodCur int

	loginID    string
	cancelling bool
	link       string
	instr      string
	opened     bool
	userCode   string
	verifyURI  string
	progress   []string
	infos      []string
	prompt     *loginPrompt
	bodyH      int
}

type authProvsMsg struct {
	gen   int
	provs []AuthProvider
	err   error
}

type authStartMsg struct {
	gen int
	id  string
	err error
}

type authSentMsg struct {
	gen int
	err error
}

type authLogoutMsg struct {
	gen      int
	provider AuthProvider
	err      error
}

// loginModelsMsg reports how many models a provider offers once it is signed in.
type loginModelsMsg struct {
	provider AuthProvider
	n        int
	err      error
}

type urlOpenedMsg struct{ err error }

// ---- opening ----

func (m *Model) openLogin(arg string) tea.Cmd  { return m.openAuth("login", arg) }
func (m *Model) openLogout(arg string) tea.Cmd { return m.openAuth("logout", arg) }

// openAuth opens the window, or the explanation when in-window sign-in is not available.
func (m *Model) openAuth(kind, arg string) tea.Cmd {
	if m.be == nil || !m.be.CanLogin() {
		return m.loginFallback(kind)
	}
	m.closeDialogsForViewer()
	m.lg = &loginWin{kind: kind, stage: lsLoading, direct: strings.TrimSpace(arg)}
	return m.loginLoad()
}

func (m *Model) closeLogin() { m.lg = nil }

func (m *Model) loginLoad() tea.Cmd {
	l := m.lg
	l.gen++
	l.stage = lsLoading
	gen, be := l.gen, m.be
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		provs, err := be.AuthProviders(ctx)
		return authProvsMsg{gen: gen, provs: provs, err: err}
	}
}

func (m *Model) loginProviders(msg authProvsMsg) tea.Cmd {
	l := m.lg
	if l == nil || msg.gen != l.gen {
		return nil
	}
	if msg.err != nil {
		l.stage, l.err = lsFailed, "could not list the providers: "+briefErr(msg.err)
		return nil
	}
	l.provs = msg.provs
	sort.SliceStable(l.provs, func(i, j int) bool { return strings.ToLower(l.provs[i].Name) < strings.ToLower(l.provs[j].Name) })
	l.stage, l.err, l.notice = lsProviders, "", ""
	if l.cursor >= len(l.rows()) {
		l.cursor = 0
	}
	if ref := l.direct; ref != "" {
		l.direct = ""
		return m.loginDirect(ref)
	}
	return nil
}

// loginDirect goes straight to the provider named on the command line.
func (m *Model) loginDirect(ref string) tea.Cmd {
	l := m.lg
	ref = strings.ToLower(strings.TrimSpace(ref))
	var hit *AuthProvider
	for i := range l.provs {
		p := &l.provs[i]
		if strings.ToLower(p.ID) == ref || strings.ToLower(p.Name) == ref {
			hit = p
			break
		}
	}
	if hit == nil {
		l.notice = "no provider called " + ansi.Truncate(ref, 40, "…") + ": choose one from the list"
		return nil
	}
	for i, r := range l.rows() {
		if r.p.ID == hit.ID {
			l.cursor = i
		}
	}
	return m.loginChoose(*hit)
}

// loginRow is one selectable provider of the list.
type loginRow struct{ p AuthProvider }

// rows are the providers the list offers, in the order they are drawn: subscriptions first.
func (l *loginWin) rows() []loginRow {
	var subs, keys []loginRow
	for _, p := range l.provs {
		if l.kind == "logout" && !p.Status.Configured {
			continue
		}
		switch {
		case p.OAuth:
			subs = append(subs, loginRow{p})
		case p.APIKey:
			keys = append(keys, loginRow{p})
		}
	}
	return append(subs, keys...)
}

// statusText says how a provider is signed in.
func statusText(s AuthStatus) string {
	if !s.Configured {
		return ""
	}
	switch s.Source {
	case "stored":
		if s.OAuth {
			return "signed in (subscription)"
		}
		return "signed in (stored key)"
	case "environment":
		if s.Label != "" {
			return "signed in (" + s.Label + ")"
		}
		return "signed in (environment variable)"
	case "runtime":
		return "signed in (this run only)"
	}
	return "signed in"
}

// ---- choosing a provider and a method ----

func (m *Model) loginChoose(p AuthProvider) tea.Cmd {
	l := m.lg
	l.notice = ""
	if l.kind == "logout" {
		if !p.Status.Configured || p.Status.Source != "stored" {
			if p.Status.Source == "environment" && p.Status.Label != "" {
				l.notice = p.Name + " comes from " + p.Status.Label + ": unset it in your shell to sign out"
			} else {
				l.notice = p.Name + " has no stored sign-in to remove here"
			}
			return nil
		}
		l.prov, l.stage = p, lsConfirm
		return nil
	}
	l.prov = p
	switch {
	case p.OAuth && p.APIKey:
		l.stage, l.methodCur = lsMethod, 0
		return nil
	case p.OAuth:
		return m.loginBegin(p, "oauth")
	case p.APIKey:
		return m.loginBegin(p, "api_key")
	}
	l.notice = p.Name + " cannot be signed in to from here"
	return nil
}

func (m *Model) loginBegin(p AuthProvider, method string) tea.Cmd {
	l := m.lg
	l.prov, l.method = p, method
	l.stage, l.err, l.notice = lsRunning, "", ""
	l.loginID, l.cancelling = "", false
	l.link, l.instr, l.opened, l.userCode, l.verifyURI = "", "", false, "", ""
	l.progress, l.infos, l.prompt = nil, nil, nil
	l.gen++
	gen, be, id := l.gen, m.be, p.ID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		lid, err := be.AuthLogin(ctx, id, method)
		return authStartMsg{gen: gen, id: lid, err: err}
	}
}

func (m *Model) loginStarted(msg authStartMsg) tea.Cmd {
	l := m.lg
	if l == nil || msg.gen != l.gen || l.stage != lsRunning {
		return nil
	}
	if msg.err != nil {
		l.stage, l.err = lsFailed, briefErr(msg.err)
		return nil
	}
	if l.loginID == "" {
		l.loginID = msg.id
	}
	return nil
}

// briefErr is an error as one short line. Errors here come from the bridge, never from a typed value.
func briefErr(err error) string {
	switch {
	case errors.Is(err, bridge.ErrNoBridge):
		return "the companion extension is not connected"
	case errors.Is(err, context.DeadlineExceeded):
		return "Pi did not answer in time"
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// ---- events from the extension ----

// authEvent takes one of the extension's auth.* pushes. Only the sign-in in progress is listened to.
func (m *Model) authEvent(ev BridgeEvent) tea.Cmd {
	l := m.lg
	if l == nil || l.stage != lsRunning || l.cancelling {
		return nil
	}
	var d struct {
		LoginID         string `json:"loginId"`
		Type            string `json:"type"`
		URL             string `json:"url"`
		Instructions    string `json:"instructions"`
		UserCode        string `json:"userCode"`
		VerificationURI string `json:"verificationUri"`
		Message         string `json:"message"`
		PromptID        string `json:"promptId"`
		Placeholder     string `json:"placeholder"`
		Options         []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
		} `json:"options"`
		Links []struct {
			Label string `json:"label"`
			URL   string `json:"url"`
		} `json:"links"`
		OK        bool   `json:"ok"`
		Error     string `json:"error"`
		Cancelled bool   `json:"cancelled"`
	}
	if json.Unmarshal(ev.Data, &d) != nil {
		return nil
	}
	// the first event of a flow can beat the reply that names it: adopt its id
	if l.loginID == "" {
		l.loginID = d.LoginID
	}
	if d.LoginID != l.loginID {
		return nil
	}
	switch ev.Topic {
	case "auth.event":
		switch d.Type {
		case "auth_url":
			l.link, l.instr = d.URL, d.Instructions
			if httpsURL(d.URL) && !l.opened {
				l.opened = true
				return m.openURL(d.URL)
			}
		case "device_code":
			l.userCode, l.verifyURI = d.UserCode, d.VerificationURI
		case "progress":
			if d.Message != "" {
				l.progress = append(l.progress, d.Message)
			}
		default:
			if d.Message != "" {
				l.infos = append(l.infos, d.Message)
			}
			for _, lk := range d.Links {
				if httpsURL(lk.URL) {
					l.infos = append(l.infos, lk.Label+": "+lk.URL)
				}
			}
		}
	case "auth.prompt":
		p := &loginPrompt{id: d.PromptID, typ: d.Type, message: d.Message, placeholder: d.Placeholder}
		for _, o := range d.Options {
			p.options = append(p.options, loginOpt{o.ID, o.Label})
		}
		l.prompt = p
	case "auth.done":
		return m.loginFinished(d.OK, d.Error, d.Cancelled)
	}
	return nil
}

func (m *Model) loginFinished(ok bool, errText string, cancelled bool) tea.Cmd {
	l := m.lg
	l.prompt = nil
	switch {
	case ok:
		p := l.prov
		m.closeLogin()
		return tea.Batch(m.showToast("signed in to "+p.Name), m.loginCheckModels(p), m.loadFacts())
	case cancelled:
		return m.loginLoad()
	}
	l.stage, l.err = lsFailed, errText
	if l.err == "" {
		l.err = "the sign-in failed"
	}
	return nil
}

// loginCheckModels asks Pi for its models after a sign-in, so the models of the new provider show in
// ctrl+l at once (Pi updates its list in place; no restart) and the user is told if none did.
func (m *Model) loginCheckModels(p AuthProvider) tea.Cmd {
	if m.be == nil {
		return nil
	}
	be := m.be
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		r, err := be.Call(ctx, map[string]any{"type": "get_available_models"})
		if err != nil {
			return loginModelsMsg{provider: p, err: err}
		}
		var d struct {
			Models []modelInfo `json:"models"`
		}
		if json.Unmarshal(r.Data, &d) != nil {
			return loginModelsMsg{provider: p, err: errors.New("bad model list")}
		}
		n := 0
		for _, mo := range d.Models {
			if mo.Provider == p.ID {
				n++
			}
		}
		return loginModelsMsg{provider: p, n: n}
	}
}

func (m *Model) loginModels(msg loginModelsMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		return nil
	case msg.n == 0:
		return m.showToast("signed in to " + msg.provider.Name + ", but Pi lists no models for it yet")
	}
	return m.showToast(fmt.Sprintf("signed in to %s: %d model%s in ctrl+l", msg.provider.Name, msg.n, plural(msg.n)))
}

// ---- links ----

// httpsURL says whether s is an https address that is safe to hand to a browser.
func httpsURL(s string) bool {
	if !strings.HasPrefix(s, "https://") || strings.ContainsAny(s, " \t\r\n\x00") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// openURL opens an https address in the default browser. The address is one argument to the opener:
// there is no shell. Anything that is not https is never opened. A missing opener is not an error:
// the link is shown and can be copied.
func (m *Model) openURL(u string) tea.Cmd {
	if !httpsURL(u) {
		return nil
	}
	if m.opener != nil {
		return m.opener(u)
	}
	return func() tea.Msg {
		name := "xdg-open"
		if runtime.GOOS == "darwin" {
			name = "open"
		}
		bin, err := exec.LookPath(name)
		if err != nil {
			return urlOpenedMsg{err: err}
		}
		c := exec.Command(bin, u) // nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command
		if err := c.Start(); err != nil {
			return urlOpenedMsg{err: err}
		}
		go func() { _ = c.Wait() }()
		return urlOpenedMsg{}
	}
}

// ---- keys ----

func (m *Model) loginKey(msg tea.KeyPressMsg) tea.Cmd {
	l := m.lg
	k := msg.String()
	switch l.stage {
	case lsLoading:
		if k == "esc" || k == "q" || k == "ctrl+c" {
			m.closeLogin()
		}
	case lsProviders:
		return m.loginListKey(k)
	case lsMethod:
		switch k {
		case "esc", "q":
			l.stage = lsProviders
		case "j", "down":
			l.methodCur = min(l.methodCur+1, 1)
		case "k", "up":
			l.methodCur = max(l.methodCur-1, 0)
		case "enter":
			method := []string{"oauth", "api_key"}[l.methodCur]
			return m.loginBegin(l.prov, method)
		case "ctrl+c":
			m.closeLogin()
		}
	case lsRunning:
		return m.loginRunKey(msg)
	case lsFailed:
		switch k {
		case "enter", "r":
			if l.method != "" && l.prov.ID != "" {
				return m.loginBegin(l.prov, l.method)
			}
			return m.loginLoad()
		case "esc":
			return m.loginLoad()
		case "q", "ctrl+c":
			m.closeLogin()
		}
	case lsConfirm:
		switch k {
		case "y", "Y", "enter":
			return m.loginLogout(l.prov)
		case "n", "N", "esc":
			l.stage = lsProviders
		case "ctrl+c":
			m.closeLogin()
		}
	}
	return nil
}

func (m *Model) loginListKey(k string) tea.Cmd {
	l := m.lg
	rows := l.rows()
	page := max(l.bodyH-2, 1)
	switch k {
	case "esc", "q", "ctrl+c":
		m.closeLogin()
	case "j", "down":
		l.cursor = min(l.cursor+1, max(len(rows)-1, 0))
	case "k", "up":
		l.cursor = max(l.cursor-1, 0)
	case "pgdown", "ctrl+d":
		l.cursor = min(l.cursor+page, max(len(rows)-1, 0))
	case "pgup", "ctrl+u":
		l.cursor = max(l.cursor-page, 0)
	case "g", "home":
		l.cursor = 0
	case "G", "end":
		l.cursor = max(len(rows)-1, 0)
	case "r":
		return m.loginLoad()
	case "enter":
		if l.cursor >= 0 && l.cursor < len(rows) {
			return m.loginChoose(rows[l.cursor].p)
		}
	}
	l.notice = ""
	return nil
}

func (m *Model) loginRunKey(msg tea.KeyPressMsg) tea.Cmd {
	l := m.lg
	k := msg.String()
	if k == "ctrl+c" {
		return m.loginCancel(true)
	}
	if p := l.prompt; p != nil {
		switch {
		case k == "esc":
			return m.loginCancel(false)
		case p.typ == "select":
			switch k {
			case "j", "down":
				p.sel = min(p.sel+1, max(len(p.options)-1, 0))
			case "k", "up":
				p.sel = max(p.sel-1, 0)
			case "enter":
				if p.sel < len(p.options) {
					return m.loginAnswer(p.options[p.sel].id)
				}
			}
		default:
			// Pi asks for the pasted code at the same moment it shows the link, so the link must be
			// copyable while the field is open: c and x do it while the field is empty (a code is
			// pasted, not typed), and ctrl+y always does.
			if k == "ctrl+y" && l.link != "" {
				return m.copyText(l.link)
			}
			if p.typ == "manual_code" && len(p.input) == 0 && msg.Mod == 0 {
				switch {
				case k == "c" && l.link != "":
					return m.copyText(l.link)
				case k == "x" && l.userCode != "":
					return m.copyText(l.userCode)
				}
			}
			switch k {
			case "enter":
				if len(p.input) > 0 {
					return m.loginAnswer(string(p.input))
				}
			case "backspace":
				if len(p.input) > 0 {
					p.input = p.input[:len(p.input)-1]
				}
			case "ctrl+u":
				p.input = nil
			default:
				if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt) == 0 {
					p.input = append(p.input, []rune(msg.Text)...)
				}
			}
		}
		return nil
	}
	switch k {
	case "esc":
		return m.loginCancel(false)
	case "c":
		return m.copyText(l.link)
	case "x":
		return m.copyText(l.userCode)
	case "o":
		return m.openURL(firstNonEmpty(l.link, l.verifyURI))
	}
	return nil
}

// loginPaste puts pasted text into the prompt that is open.
func (m *Model) loginPaste(s string) {
	if l := m.lg; l != nil && l.stage == lsRunning && l.prompt != nil && l.prompt.typ != "select" {
		l.prompt.input = append(l.prompt.input, []rune(strings.TrimSpace(strings.ReplaceAll(s, "\n", "")))...)
	}
}

// loginAnswer sends the prompt's answer. The value is handed to the backend and nothing else.
func (m *Model) loginAnswer(value string) tea.Cmd {
	l := m.lg
	p := l.prompt
	l.prompt = nil
	gen, be, lid, pid := l.gen, m.be, l.loginID, p.id
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return authSentMsg{gen: gen, err: be.AuthAnswer(ctx, lid, pid, value)}
	}
}

func (m *Model) loginSent(msg authSentMsg) tea.Cmd {
	l := m.lg
	if l == nil || msg.gen != l.gen || msg.err == nil {
		return nil
	}
	if l.stage == lsRunning {
		l.stage, l.err = lsFailed, briefErr(msg.err)
	}
	return nil
}

// loginCancel stops the flow and shows the list again. With closing, the window goes too.
func (m *Model) loginCancel(closing bool) tea.Cmd {
	l := m.lg
	lid, be := l.loginID, m.be
	l.cancelling, l.prompt = true, nil
	if closing {
		m.closeLogin()
		return func() tea.Msg {
			if lid != "" {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = be.AuthCancel(ctx, lid)
			}
			return nil
		}
	}
	l.gen++
	gen := l.gen
	l.stage = lsLoading
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if lid != "" {
			_ = be.AuthCancel(ctx, lid)
		}
		provs, err := be.AuthProviders(ctx)
		return authProvsMsg{gen: gen, provs: provs, err: err}
	}
}

func (m *Model) loginLogout(p AuthProvider) tea.Cmd {
	l := m.lg
	l.gen++
	gen, be := l.gen, m.be
	l.stage = lsLoading
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return authLogoutMsg{gen: gen, provider: p, err: be.AuthLogout(ctx, p.ID)}
	}
}

func (m *Model) loginLoggedOut(msg authLogoutMsg) tea.Cmd {
	l := m.lg
	if l == nil || msg.gen != l.gen {
		return nil
	}
	if msg.err != nil {
		l.stage, l.err, l.method = lsFailed, "could not sign out of "+msg.provider.Name+": "+briefErr(msg.err), ""
		return nil
	}
	// the window then shows the providers as they are now, with this one signed out
	l.kind = "login"
	return tea.Batch(m.showToast("signed out of "+msg.provider.Name), m.loginLoad())
}

// ---- mouse ----

func (m *Model) loginMouse(msg tea.MouseMsg) tea.Cmd {
	if _, ok := msg.(tea.MouseWheelMsg); ok && m.lg.stage == lsProviders {
		if d := wheelDir(msg.Mouse()); d != 0 {
			rows := m.lg.rows()
			m.lg.cursor = min(max(m.lg.cursor+d, 0), max(len(rows)-1, 0))
		}
	}
	return nil
}

// ---- the fallback ----

// loginFallback explains why sign-in cannot run in the window and offers the plain-pi hand-over.
func (m *Model) loginFallback(kind string) tea.Cmd {
	m.picker = "loginfb"
	m.loginFbKind = kind
	verb := map[string]string{"login": "sign in", "logout": "sign out"}[kind]
	m.OpenDialog(dialog.Frame{
		Title: "/" + kind + " needs the companion extension",
		Items: []dialog.Item{{Label: "Hand the terminal to plain pi to " + verb}, {Label: "Close"}},
		Preview: []string{
			"creampi signs you in inside its own window, using a small companion",
			"extension that runs inside Pi. It is not available here: it may not be",
			"connected, the installed copy may be older than this creampi, or this",
			"Pi may not offer the sign-in it needs.",
			"",
			"If it is the installed copy, `creampi install` refreshes it.",
			"Meanwhile plain pi can " + verb + ": creampi gives it the terminal,",
			"then restarts Pi on this session to pick up the credentials.",
		},
		Help: "enter choose · esc close",
	})
	return nil
}

func (m *Model) loginFallbackChoice() tea.Cmd {
	top := m.dialogs.Top()
	kind := m.loginFbKind
	m.picker = ""
	if top == nil || top.Cursor != 0 {
		m.closeDialog()
		return nil
	}
	m.closeDialog()
	return m.handOverToPi(kind)
}

// ---- drawing ----

func (m *Model) loginLines(cw int) (lines []string, help string) {
	l := m.lg
	st := &m.styles
	switch l.stage {
	case lsLoading:
		return []string{st.Faint.Render("loading…")}, "esc close"
	case lsProviders:
		return m.loginListLines(cw), "j/k move · enter choose · r reload · esc close"
	case lsMethod:
		opts := []string{"Subscription (sign in with the browser)", "API key (paste a key)"}
		out := []string{st.Base.Bold(true).Render(l.prov.Name), st.Muted.Render("How do you want to sign in?"), ""}
		for i, o := range opts {
			if i == l.methodCur {
				out = append(out, st.Primary.Render("▸ "+o))
			} else {
				out = append(out, st.Subtle.Render("  "+o))
			}
		}
		return out, "j/k move · enter choose · esc back"
	case lsConfirm:
		return []string{
			st.Warn.Render("Sign out of " + l.prov.Name + "?"),
			st.Muted.Render("Pi removes the stored sign-in. Your sessions are not touched."),
		}, "y/enter sign out · n/esc keep it"
	case lsFailed:
		out := []string{st.Err.Render("✗ " + ansi.Truncate(l.err, cw-2, "…"))}
		help = "enter try again · esc back to the list"
		if l.prov.Name != "" && l.method != "" {
			out = append([]string{st.Base.Bold(true).Render(l.prov.Name), ""}, out...)
		}
		return out, help
	}
	return m.loginRunLines(cw, m.overlayBodyRows(8))
}

func (m *Model) loginListLines(cw int) []string {
	l := m.lg
	st := &m.styles
	rows := l.rows()
	if len(rows) == 0 {
		msg := "No providers to sign in to."
		if l.kind == "logout" {
			msg = "You are not signed in to any provider."
		}
		return []string{st.Muted.Render(msg)}
	}
	var out []string
	cursorLine := 0
	group := ""
	nameW := 0
	for _, r := range rows {
		nameW = max(nameW, min(ansi.StringWidth(r.p.Name), cw/2))
	}
	for i, r := range rows {
		g := "API keys"
		if r.p.OAuth {
			g = "Subscriptions"
		}
		if g != group {
			if group != "" {
				out = append(out, "")
			}
			out = append(out, st.Base.Bold(true).Render(g))
			group = g
		}
		name := padTo(ansi.Truncate(r.p.Name, nameW, "…"), nameW)
		status := statusText(r.p.Status)
		line := name
		if status != "" {
			line += "  " + st.OK.Render(status)
		}
		if i == l.cursor {
			cursorLine = len(out)
			out = append(out, ansi.Truncate(st.Primary.Render("▸ ")+st.Primary.Render(name)+func() string {
				if status == "" {
					return ""
				}
				return "  " + st.OK.Render(status)
			}(), cw, "…"))
			continue
		}
		out = append(out, ansi.Truncate("  "+st.Subtle.Render(name)+func() string {
			if status == "" {
				return ""
			}
			return "  " + st.OK.Render(status)
		}(), cw, "…"))
	}
	if l.notice != "" {
		out = append(out, "", st.Warn.Render(ansi.Truncate(l.notice, cw, "…")))
	}
	// keep the cursor on screen
	l.bodyH = max(l.bodyH, 1)
	if cursorLine < l.scroll {
		l.scroll = cursorLine
	}
	if cursorLine >= l.scroll+l.bodyH {
		l.scroll = cursorLine - l.bodyH + 1
	}
	return out
}

// loginRunLines draws a running flow. The essentials are the link, the code and the field being
// typed in, so when the window is short the rest gives way, step by step, until they fit.
func (m *Model) loginRunLines(cw, budget int) ([]string, string) {
	var lines []string
	var help string
	for level := 0; level <= 4; level++ {
		lines, help = m.loginRunLevel(cw, level)
		if len(lines) <= budget {
			return lines, help
		}
	}
	return lines[len(lines)-budget:], help // the end holds the field and the hints
}

func (m *Model) loginRunLevel(cw, level int) ([]string, string) {
	l := m.lg
	st := &m.styles
	title := "Signing in to " + l.prov.Name
	if l.method == "api_key" {
		title = "API key for " + l.prov.Name
	}
	var out []string
	if level < 4 { // the last level has no room for a title: the link, the code and the field are what matters
		out = append(out, st.Base.Bold(true).Render(ansi.Truncate(title, cw, "…")))
	}
	gap := func() {
		if level == 0 && len(out) > 0 && out[len(out)-1] != "" {
			out = append(out, "")
		}
	}
	wrap := func(style lipgloss.Style, indent, text string) {
		if level >= 3 {
			out = append(out, indent+style.Render(ansi.Truncate(text, max(cw-ansi.StringWidth(indent), 10), "…")))
			return
		}
		for _, ln := range strings.Split(ansi.Wrap(text, max(cw-ansi.StringWidth(indent), 10), ""), "\n") {
			out = append(out, indent+style.Render(ln))
		}
	}
	gap()
	if l.link != "" {
		if l.instr != "" && level < 2 {
			wrap(st.Muted, "", l.instr)
		}
		if level < 4 {
			out = append(out, st.Muted.Render("Open this address:"))
		}
		wrap(st.Primary, "  ", l.link)
		switch {
		case l.opened && level < 2:
			out = append(out, st.Faint.Render("  (opened in your browser)"))
		case !httpsURL(l.link):
			out = append(out, st.Warn.Render("  not an https address: not opened"))
		}
		gap()
	}
	if l.userCode != "" {
		out = append(out, st.Muted.Render("Enter this code:  ")+st.Warn.Bold(true).Render(l.userCode))
		if l.verifyURI != "" && level < 4 {
			wrap(st.Primary, "  at ", l.verifyURI)
		}
		gap()
	}
	if level < 3 {
		for _, s := range l.infos {
			wrap(st.Muted, "", s)
		}
		keep := 3
		if level >= 2 {
			keep = 1
		}
		for _, s := range l.progress[max(len(l.progress)-keep, 0):] {
			out = append(out, st.Faint.Render("… "+ansi.Truncate(s, cw-2, "…")))
		}
	}
	help := "esc cancel"
	switch p := l.prompt; {
	case p == nil:
		out = append(out, st.Faint.Render("waiting…"))
		var hints []string
		if l.link != "" {
			hints = append(hints, "c copy link")
		}
		if httpsURL(firstNonEmpty(l.link, l.verifyURI)) {
			hints = append(hints, "o open")
		}
		if l.userCode != "" {
			hints = append(hints, "x copy code")
		}
		help = strings.Join(append(hints, "esc cancel"), " · ")
	case p.typ == "select":
		gap()
		out = append(out, st.Muted.Render(ansi.Truncate(p.message, cw, "…")))
		for i, o := range p.options {
			if i == p.sel {
				out = append(out, st.Primary.Render("▸ "+o.label))
			} else {
				out = append(out, st.Subtle.Render("  "+o.label))
			}
		}
		help = "j/k move · enter choose · esc cancel"
	default:
		gap()
		out = append(out, st.Muted.Render(ansi.Truncate(p.message, cw, "…")))
		shown := string(p.input)
		if p.typ == "secret" || l.method == "api_key" { // a key is never shown
			shown = strings.Repeat("•", len(p.input))
		}
		field := st.Base.Render(shown) + st.Primary.Render("▌")
		if len(p.input) == 0 && p.placeholder != "" {
			field = st.Primary.Render("▌") + st.Faint.Render(p.placeholder)
		}
		out = append(out, "  "+ansi.Truncate(field, cw-2, "…"))
		help = "enter send · ctrl+u clear · esc cancel"
		if p.typ == "manual_code" && l.link != "" {
			help = "paste the code, enter sends · c copy link · esc cancel"
			if l.userCode != "" {
				help = "paste the code · c copy link · x copy code · esc cancel"
			}
		}
	}
	return out, help
}

// loginLayer draws the window centred over the screen.
func (m *Model) loginLayer() *lipgloss.Layer {
	l := m.lg
	if l == nil {
		return nil
	}
	st := &m.styles
	boxW := min(m.w-2, 84)
	cw := max(boxW-4, 20)
	capH := m.overlayBodyRows(9) // the list leaves the mode line and a margin
	if l.stage != lsProviders {
		capH = m.overlayBodyRows(8) // a flow needs every row it can get
	}
	l.bodyH = max(capH, 3)
	lines, help := m.loginLines(cw)
	bodyH := max(min(len(lines), capH), 1)
	if l.stage == lsProviders {
		l.scroll = min(max(l.scroll, 0), max(len(lines)-bodyH, 0))
	} else {
		l.scroll = 0
	}
	view := lines[min(l.scroll, len(lines)):min(l.scroll+bodyH, len(lines))]
	for len(view) < bodyH {
		view = append(view, "")
	}
	if l.stage == lsProviders {
		if l.scroll > 0 {
			view[0] = ansi.Truncate(view[0], max(cw-10, 4), "") + st.Faint.Render(" ↑ more")
		}
		if l.scroll+bodyH < len(lines) {
			view[bodyH-1] = ansi.Truncate(view[bodyH-1], max(cw-10, 4), "") + st.Faint.Render(" ↓ more")
		}
	}
	title := "Sign in"
	if l.kind == "logout" {
		title = "Sign out"
	}
	box := m.overlayBox(st.Primary.Bold(true).Render(title), view, help, boxW, cw)
	bw, bh := lipgloss.Size(box)
	return lipgloss.NewLayer(box).X(max((m.w-bw)/2, 0)).Y(max((m.h-bh)/2, 0)).Z(25)
}
