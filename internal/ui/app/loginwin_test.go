package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

func provs() []AuthProvider {
	return []AuthProvider{
		{ID: "openrouter", Name: "OpenRouter", APIKey: true},
		{ID: "anthropic", Name: "Claude (Anthropic)", OAuth: true, APIKey: true, Subscription: true, Status: AuthStatus{Configured: true, Source: "stored", OAuth: true}},
		{ID: "openai-codex", Name: "ChatGPT Plus/Pro (Codex)", OAuth: true, Subscription: true},
		{ID: "opencode-go", Name: "OpenCode Go", APIKey: true, Status: AuthStatus{Configured: true, Source: "stored"}},
		{ID: "xai", Name: "xAI", APIKey: true, Status: AuthStatus{Configured: true, Source: "environment", Label: "XAI_API_KEY"}},
	}
}

func loginRig(t *testing.T, w, h int) (*Model, *fakeBackend, *[]string) {
	t.Helper()
	be := &fakeBackend{canLogin: true, authProvs: provs()}
	be.respond = func(cmd map[string]any) (rpc.Response, error) {
		if cmd["type"] == "get_available_models" {
			return rpc.Response{Data: json.RawMessage(`{"models":[{"id":"c1","provider":"anthropic"},{"id":"c2","provider":"anthropic"},{"id":"o1","provider":"openrouter"}]}`)}, nil
		}
		return rpc.Response{Data: json.RawMessage(`{}`)}, nil
	}
	m := newModel(be)
	m.Resize(w, h)
	conversation(m, 2)
	var opened []string
	m.opener = func(u string) tea.Cmd { opened = append(opened, u); return nil }
	return m, be, &opened
}

func openLoginWin(m *Model, arg string) {
	run(m, m.openLogin(arg))
	m.Render()
}

func bridgeEv(topic string, v any) BridgeEvent {
	b, _ := json.Marshal(v)
	return BridgeEvent{Topic: topic, Data: b}
}

func send(m *Model, topic string, v any) {
	_, cmd := m.Update(bridgeEv(topic, v))
	run(m, cmd)
}

func TestLoginListsProvidersInTwoGroupsWithTheirStatus(t *testing.T) {
	m, _, _ := loginRig(t, 100, 30)
	openLoginWin(m, "")
	if m.mode().Name != "LOGIN" {
		t.Fatalf("mode %s", m.mode().Name)
	}
	out := screen(m)
	i, j := strings.Index(out, "Subscriptions"), strings.Index(out, "API keys")
	if i < 0 || j < 0 || i > j {
		t.Fatalf("groups:\n%s", out)
	}
	sub, keys := out[i:j], out[j:]
	for _, want := range []string{"Claude (Anthropic)", "signed in (subscription)", "ChatGPT Plus/Pro (Codex)"} {
		if !strings.Contains(sub, want) {
			t.Errorf("%q should be under Subscriptions:\n%s", want, out)
		}
	}
	for _, want := range []string{"OpenRouter", "OpenCode Go", "signed in (stored key)", "xAI", "signed in (XAI_API_KEY)"} {
		if !strings.Contains(keys, want) {
			t.Errorf("%q should be under API keys:\n%s", want, out)
		}
	}
	if strings.Contains(sub, "OpenRouter") {
		t.Error("OpenRouter is an API-key provider")
	}
}

func TestLoginWithAProviderGoesStraightToItsAPIKeyAndMasksTheKey(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	openLoginWin(m, "openrouter")
	if got := strings.Join(be.loginCalls, ","); got != "openrouter/api_key" {
		t.Fatalf("login calls %q", got)
	}
	send(m, "auth.prompt", map[string]any{"loginId": "L1", "promptId": "p1", "type": "secret", "message": "Enter OpenRouter API key"})
	const key = "sk-or-v1-TYPED-SECRET-KEY"
	typeText(m, key)
	out := screen(m)
	if strings.Contains(out, "TYPED-SECRET") || strings.Contains(out, "sk-or") || !strings.Contains(out, strings.Repeat("•", len(key))) {
		t.Errorf("the key must be masked:\n%s", out)
	}
	if !strings.Contains(out, "Enter OpenRouter API key") {
		t.Errorf("the prompt's message is missing:\n%s", out)
	}
	pressRun(m, "enter")
	if len(be.loginAnswers) != 1 || be.loginAnswers[0] != "L1/p1="+key {
		t.Fatalf("answers %v", be.loginAnswers)
	}
	send(m, "auth.done", map[string]any{"loginId": "L1", "ok": true})
	if m.lg != nil {
		t.Fatal("success closes the window")
	}
	if !strings.Contains(m.toast, "signed in to OpenRouter") || !strings.Contains(m.toast, "1 model") {
		t.Errorf("toast %q", m.toast)
	}
	for _, s := range []string{screen(m), m.toast} {
		if strings.Contains(s, "TYPED-SECRET") {
			t.Errorf("the key reached the screen: %q", s)
		}
	}
}

func TestBrowserSignInShowsTheLinkOpensItCopiesItAndTakesAPastedCode(t *testing.T) {
	m, be, opened := loginRig(t, 100, 30)
	var copied []string
	m.copier = clipRecorder(&copied)
	openLoginWin(m, "")
	pressRun(m, "j") // Claude is the first subscription (sorted by name: ChatGPT, Claude)
	for m.lg.rows()[m.lg.cursor].p.ID != "anthropic" {
		pressRun(m, "j")
	}
	pressRun(m, "enter")
	if m.lg.stage != lsMethod || !strings.Contains(screen(m), "How do you want to sign in?") {
		t.Fatalf("a provider with both methods asks which:\n%s", screen(m))
	}
	pressRun(m, "enter") // the first choice: subscription
	if got := strings.Join(be.loginCalls, ","); got != "anthropic/oauth" {
		t.Fatalf("login calls %q", got)
	}
	// the event may beat the reply that names the flow
	send(m, "auth.event", map[string]any{"loginId": "L1", "type": "auth_url", "url": "https://claude.example/authorize?x=1", "instructions": "Approve the sign-in"})
	out := screen(m)
	for _, want := range []string{"https://claude.example/authorize?x=1", "Approve the sign-in", "opened in your browser", "c copy link"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if len(*opened) != 1 || (*opened)[0] != "https://claude.example/authorize?x=1" {
		t.Errorf("opened %v", *opened)
	}
	send(m, "auth.event", map[string]any{"loginId": "L1", "type": "progress", "message": "waiting for the browser"})
	if !strings.Contains(screen(m), "waiting for the browser") {
		t.Error("progress is not shown")
	}
	pressRun(m, "c")
	if len(copied) != 1 || copied[0] != "https://claude.example/authorize?x=1" {
		t.Errorf("copied %v", copied)
	}
	// Pi asks for the code
	send(m, "auth.prompt", map[string]any{"loginId": "L1", "promptId": "p1", "type": "manual_code", "message": "Paste the authorization code"})
	m.Update(tea.PasteMsg{Content: "pasted-auth-code\n"})
	pressRun(m, "enter")
	if len(be.loginAnswers) != 1 || be.loginAnswers[0] != "L1/p1=pasted-auth-code" {
		t.Fatalf("answers %v", be.loginAnswers)
	}
	send(m, "auth.done", map[string]any{"loginId": "L1", "ok": true})
	if m.lg != nil || !strings.Contains(m.toast, "signed in to Claude (Anthropic)") || !strings.Contains(m.toast, "2 models") {
		t.Errorf("window %v toast %q", m.lg != nil, m.toast)
	}
	sentModels := false
	for _, c := range be.calls {
		sentModels = sentModels || c["type"] == "get_available_models"
	}
	if !sentModels {
		t.Error("the model list was not refreshed")
	}
	for _, c := range be.calls {
		if c["type"] == "prompt" {
			t.Errorf("sign-in must not send a prompt to Pi: %v", c)
		}
	}
	if be.restarts != 0 {
		t.Error("sign-in must not restart Pi")
	}
}

func TestANonHTTPSLinkIsShownAndCopyableButNeverOpened(t *testing.T) {
	m, _, opened := loginRig(t, 100, 30)
	var copied []string
	m.copier = clipRecorder(&copied)
	openLoginWin(m, "openai-codex")
	for _, bad := range []string{"http://insecure.example/auth", "file:///etc/passwd", "javascript:alert(1)", "https://ok.example/a b", "-oProxyCommand=evil", "ftp://x.example/"} {
		send(m, "auth.event", map[string]any{"loginId": "L1", "type": "auth_url", "url": bad})
		pressRun(m, "o")
	}
	if len(*opened) != 0 {
		t.Fatalf("these were opened: %v", *opened)
	}
	send(m, "auth.event", map[string]any{"loginId": "L1", "type": "auth_url", "url": "http://insecure.example/auth"})
	out := screen(m)
	if !strings.Contains(out, "not an https address") || !strings.Contains(out, "http://insecure.example/auth") {
		t.Errorf("\n%s", out)
	}
	pressRun(m, "c")
	if len(copied) != 1 || copied[0] != "http://insecure.example/auth" {
		t.Errorf("copied %v", copied)
	}
	if httpsURL("https://") || !httpsURL("https://example.com/a?b=c") {
		t.Error("httpsURL is wrong")
	}
}

func TestADeviceCodeIsShownLargeAndCopyable(t *testing.T) {
	m, _, _ := loginRig(t, 100, 30)
	var copied []string
	m.copier = clipRecorder(&copied)
	openLoginWin(m, "openai-codex")
	send(m, "auth.event", map[string]any{"loginId": "L1", "type": "device_code", "userCode": "ABCD-1234", "verificationUri": "https://device.example/activate"})
	out := screen(m)
	if !strings.Contains(out, "ABCD-1234") || !strings.Contains(out, "https://device.example/activate") || !strings.Contains(out, "x copy code") {
		t.Errorf("\n%s", out)
	}
	pressRun(m, "x")
	if len(copied) != 1 || copied[0] != "ABCD-1234" {
		t.Errorf("copied %v", copied)
	}
}

func TestAChoicePromptIsAnsweredWithTheOptionsID(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	openLoginWin(m, "openai-codex")
	send(m, "auth.prompt", map[string]any{"loginId": "L1", "promptId": "p3", "type": "select", "message": "Pick one",
		"options": []map[string]any{{"id": "a", "label": "Alpha"}, {"id": "b", "label": "Beta"}}})
	if out := screen(m); !strings.Contains(out, "Alpha") || !strings.Contains(out, "Beta") {
		t.Fatalf("\n%s", out)
	}
	pressRun(m, "j")
	pressRun(m, "enter")
	if len(be.loginAnswers) != 1 || be.loginAnswers[0] != "L1/p3=b" {
		t.Errorf("answers %v", be.loginAnswers)
	}
}

func TestEscCancelsTheFlowAndShowsTheListAgain(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	openLoginWin(m, "openai-codex")
	send(m, "auth.prompt", map[string]any{"loginId": "L1", "promptId": "p1", "type": "manual_code", "message": "Paste the authorization code"})
	typeText(m, "half-typed")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	run(m, cmd)
	if len(be.loginCancels) != 1 || be.loginCancels[0] != "L1" {
		t.Fatalf("cancels %v", be.loginCancels)
	}
	if m.lg == nil || m.lg.stage != lsProviders || !strings.Contains(screen(m), "Subscriptions") {
		t.Fatalf("the list must show again:\n%s", screen(m))
	}
	if len(be.loginAnswers) != 0 {
		t.Error("a cancelled flow must not send what was half typed")
	}
	// the extension's own "cancelled" done arrives late and changes nothing
	send(m, "auth.done", map[string]any{"loginId": "L1", "ok": false, "cancelled": true})
	if m.lg == nil || m.lg.stage != lsProviders {
		t.Error("a late done event disturbed the list")
	}
	pressRun(m, "esc")
	if m.lg != nil {
		t.Error("esc on the list closes the window")
	}
}

func TestAFailureShowsPiSReasonAndEnterTriesAgain(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	openLoginWin(m, "openai-codex")
	send(m, "auth.done", map[string]any{"loginId": "L1", "ok": false, "error": "the provider rejected the code"})
	out := screen(m)
	if !strings.Contains(out, "the provider rejected the code") || !strings.Contains(out, "enter try again") {
		t.Fatalf("\n%s", out)
	}
	pressRun(m, "enter")
	if len(be.loginCalls) != 2 || be.loginCalls[1] != "openai-codex/oauth" {
		t.Errorf("login calls %v", be.loginCalls)
	}
	send(m, "auth.done", map[string]any{"loginId": "L2", "ok": false, "error": "again"})
	pressRun(m, "esc")
	if m.lg == nil || m.lg.stage != lsProviders {
		t.Error("esc goes back to the list")
	}
}

func TestAFailedStartIsShownNotLost(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	be.loginErr = errors.New("another sign-in is already in progress")
	openLoginWin(m, "openai-codex")
	if out := screen(m); !strings.Contains(out, "another sign-in is already in progress") {
		t.Errorf("\n%s", out)
	}
}

func TestLogoutListsTheSignedInProvidersAsksAndRemoves(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	run(m, m.openLogout(""))
	m.Render()
	out := screen(m)
	if !strings.Contains(out, "Sign out") || strings.Contains(out, "ChatGPT") || strings.Contains(out, "OpenRouter") {
		t.Fatalf("only signed-in providers are listed:\n%s", out)
	}
	// an environment credential cannot be removed here
	for m.lg.rows()[m.lg.cursor].p.ID != "xai" {
		pressRun(m, "j")
	}
	pressRun(m, "enter")
	if m.lg.stage != lsProviders || !strings.Contains(screen(m), "XAI_API_KEY") || len(be.logoutCalls) != 0 {
		t.Errorf("an environment sign-in is not removable:\n%s", screen(m))
	}
	// a stored one asks first
	for m.lg.rows()[m.lg.cursor].p.ID != "anthropic" {
		pressRun(m, "k")
	}
	pressRun(m, "enter")
	if m.lg.stage != lsConfirm || !strings.Contains(screen(m), "Sign out of Claude (Anthropic)?") || len(be.logoutCalls) != 0 {
		t.Fatalf("\n%s", screen(m))
	}
	pressRun(m, "n")
	if m.lg.stage != lsProviders || len(be.logoutCalls) != 0 {
		t.Error("n keeps the sign-in")
	}
	pressRun(m, "enter")
	be.mu.Lock()
	be.authProvs[1].Status = AuthStatus{} // Pi now says it is signed out
	be.mu.Unlock()
	pressRun(m, "y")
	if got := strings.Join(be.logoutCalls, ","); got != "anthropic" {
		t.Fatalf("logout calls %q", got)
	}
	out = screen(m)
	if !strings.Contains(m.toast, "signed out of Claude") || strings.Contains(out, "signed in (subscription)") || !strings.Contains(out, "Claude (Anthropic)") {
		t.Errorf("toast %q\n%s", m.toast, out)
	}
}

func TestLogoutOfAProviderGoesStraightToTheQuestion(t *testing.T) {
	m, _, _ := loginRig(t, 100, 30)
	run(m, m.openLogout("opencode-go"))
	if m.lg.stage != lsConfirm || m.lg.prov.ID != "opencode-go" {
		t.Errorf("stage %d prov %s", m.lg.stage, m.lg.prov.ID)
	}
}

func TestAnUnknownProviderNamedOnTheCommandLineKeepsTheList(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	openLoginWin(m, "nonesuch")
	if m.lg.stage != lsProviders || len(be.loginCalls) != 0 || !strings.Contains(screen(m), "no provider called nonesuch") {
		t.Errorf("\n%s", screen(m))
	}
}

func TestSlashLoginAndLogoutAreLocalCommands(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	submitLine(m, "/login openrouter")
	if m.lg == nil || len(sentToPi(be)) != 0 {
		t.Errorf("open %v sent %v", m.lg != nil, sentToPi(be))
	}
	pressRun(m, "ctrl+c")
	submitLine(m, "/logout")
	if m.lg == nil || m.lg.kind != "logout" {
		t.Error("/logout opens the window")
	}
}

// ---- 3.4: no companion extension ----

func TestWithoutTheFeatureLoginExplainsAndOffersThePlainPiHandOver(t *testing.T) {
	be := &fakeBackend{} // canLogin is false
	m := newModel(be)
	m.Resize(100, 30)
	var got []string
	m.execPi = func(args []string, what string) tea.Cmd {
		got = append(args, what)
		return func() tea.Msg { return loginDoneMsg{what: what} }
	}
	submitLine(m, "/login")
	out := screen(m)
	for _, want := range []string{"needs the companion extension", "creampi install", "plain pi"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	if m.mode().Name != "LOGIN" || m.lg != nil || len(got) != 0 {
		t.Errorf("mode %s window %v handed over %v", m.mode().Name, m.lg != nil, got)
	}
	pressRun(m, "enter")
	if strings.Join(got, " ") != "--no-session login" || be.restarts != 1 {
		t.Errorf("hand-over %v restarts %d", got, be.restarts)
	}
	// closing instead hands over nothing
	got = nil
	submitLine(m, "/logout")
	pressRun(m, "down")
	pressRun(m, "enter")
	if len(got) != 0 || m.dialogs.Top() != nil {
		t.Errorf("close handed over %v", got)
	}
}

func TestAnExtensionThatDroppedMidFlowEndsTheFlowWithAReason(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	openLoginWin(m, "openai-codex")
	be.canLogin = false
	_, cmd := m.Update(authSentMsg{gen: m.lg.gen, err: errors.New("creampi bridge is not connected")})
	run(m, cmd)
	if m.lg.stage != lsFailed || !strings.Contains(screen(m), "not connected") {
		t.Errorf("\n%s", screen(m))
	}
}

func TestLoginGoldens(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {60, 15}} {
		t.Run(fmt.Sprintf("list-%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, _ := loginRig(t, sz[0], sz[1])
			openLoginWin(m, "")
			assertFits(t, m, sz[0], sz[1])
			golden.RequireEqual(t, []byte(screen(m)))
		})
		t.Run(fmt.Sprintf("link-%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, _ := loginRig(t, sz[0], sz[1])
			openLoginWin(m, "openai-codex")
			send(m, "auth.event", map[string]any{"loginId": "L1", "type": "auth_url", "url": "https://auth.example/authorize?client=creampi&state=abc123", "instructions": "Approve the sign-in in your browser"})
			send(m, "auth.event", map[string]any{"loginId": "L1", "type": "device_code", "userCode": "ABCD-1234", "verificationUri": "https://auth.example/device"})
			assertFits(t, m, sz[0], sz[1])
			golden.RequireEqual(t, []byte(screen(m)))
		})
		t.Run(fmt.Sprintf("key-%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, _ := loginRig(t, sz[0], sz[1])
			openLoginWin(m, "openrouter")
			send(m, "auth.prompt", map[string]any{"loginId": "L1", "promptId": "p1", "type": "secret", "message": "Enter OpenRouter API key"})
			typeText(m, "sk-or-v1-0123456789")
			assertFits(t, m, sz[0], sz[1])
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
}

// Pi shows the link and asks for the pasted code at the same moment, so the link has to be
// copyable while the field is open. (Found in a real terminal: c was typed into the field.)
func TestTheLinkIsCopyableWhileThePastedCodeFieldIsOpen(t *testing.T) {
	m, be, _ := loginRig(t, 100, 30)
	var copied []string
	m.copier = clipRecorder(&copied)
	openLoginWin(m, "openai-codex")
	send(m, "auth.event", map[string]any{"loginId": "L1", "type": "auth_url", "url": "https://auth.example/authorize"})
	send(m, "auth.event", map[string]any{"loginId": "L1", "type": "device_code", "userCode": "ABCD-1234", "verificationUri": "https://auth.example/device"})
	send(m, "auth.prompt", map[string]any{"loginId": "L1", "promptId": "p1", "type": "manual_code", "message": "Paste the authorization code"})
	pressRun(m, "c")
	pressRun(m, "x")
	pressRun(m, "ctrl+y")
	if len(copied) != 3 || copied[0] != "https://auth.example/authorize" || copied[1] != "ABCD-1234" || copied[2] != "https://auth.example/authorize" {
		t.Fatalf("copied %v", copied)
	}
	if got := string(m.lg.prompt.input); got != "" {
		t.Errorf("the copy keys were typed into the field: %q", got)
	}
	if out := screen(m); !strings.Contains(out, "c copy link") {
		t.Errorf("the hint is missing:\n%s", out)
	}
	// once something is pasted, every key is text again
	m.Update(tea.PasteMsg{Content: "abc"})
	typeText(m, "cx")
	if got := string(m.lg.prompt.input); got != "abccx" {
		t.Errorf("field = %q", got)
	}
	pressRun(m, "enter")
	if len(be.loginAnswers) != 1 || be.loginAnswers[0] != "L1/p1=abccx" {
		t.Errorf("answers %v", be.loginAnswers)
	}
	// a text prompt (not a pasted code) always takes the key as text
	openLoginWin(m, "openai-codex")
	send(m, "auth.event", map[string]any{"loginId": "L2", "type": "auth_url", "url": "https://auth.example/authorize"})
	send(m, "auth.prompt", map[string]any{"loginId": "L2", "promptId": "p9", "type": "text", "message": "Name?"})
	typeText(m, "carol")
	if got := string(m.lg.prompt.input); got != "carol" {
		t.Errorf("a name starting with c was taken as a command: %q", got)
	}
}
