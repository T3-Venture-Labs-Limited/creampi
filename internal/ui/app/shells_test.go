package app

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/shell"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/shelltool"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
)

func shellModel(t *testing.T, n int) (*Model, *fakeBackend, []*shell.Session) {
	t.Helper()
	be := &fakeBackend{}
	m := newModel(be)
	mgr := shell.New(shell.Options{Grace: 400 * time.Millisecond})
	t.Cleanup(mgr.Shutdown)
	m.SetShells(mgr)
	var ss []*shell.Session
	for i := 0; i < n; i++ {
		s, err := mgr.Start(shell.Spec{Name: []string{"alpha", "beta", "gamma"}[i], Command: "sleep 300", Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		ss = append(ss, s)
	}
	return m, be, ss
}

func pidGone(pid int) bool {
	for i := 0; i < 100; i++ {
		if err := syscall.Kill(pid, 0); err != nil {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func TestQuitWithNoShellsQuitsAtOnce(t *testing.T) {
	m, be, _ := shellModel(t, 0)
	cmd := m.quit()
	if cmd == nil || !m.quitting {
		t.Fatal("expected a quit")
	}
	_ = be
}

func TestQuitWithRunningShellsAsksFirstListingThemAndCancelKeepsEverything(t *testing.T) {
	m, _, ss := shellModel(t, 2)
	if cmd := m.quit(); cmd != nil || m.quitting {
		t.Fatal("must not quit before the answer")
	}
	txt := screen(m)
	for _, want := range []string{"2 shell sessions still running", "alpha: sleep 300", "beta: sleep 300", "Cancel", "Quit and end them"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in\n%s", want, txt)
		}
	}
	pressRun(m, "enter") // Cancel is the default
	if m.quitting || m.dialogs.Len() != 0 {
		t.Fatalf("cancel should close the dialog: quitting=%v dialogs=%d", m.quitting, m.dialogs.Len())
	}
	for _, s := range ss {
		if s.State() == shell.Exited {
			t.Fatal("cancel ended a session")
		}
	}
}

func TestConfirmingQuitEndsEverySessionAndQuits(t *testing.T) {
	m, _, ss := shellModel(t, 2)
	pids := []int{ss[0].Info().Pid, ss[1].Info().Pid}
	m.quit()
	pressRun(m, "down")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || !m.quitting {
		t.Fatal("expected the quit to start")
	}
	if msg := cmd(); msg == nil {
		t.Fatal("the quit command returned nothing")
	}
	for i, pid := range pids {
		if !pidGone(pid) {
			t.Fatalf("session %d (pid %d) survived the quit", i, pid)
		}
	}
	if len(m.shellsRunning()) != 0 {
		t.Fatal("still listed running")
	}
}

func TestWorktreeMoveWarnsAboutRunningShells(t *testing.T) {
	m, _, _ := shellModel(t, 1)
	got := m.backgroundRuns()
	if len(got) != 1 || got[0] != "shell alpha" {
		t.Fatalf("%v", got)
	}
	m2 := newModel(&fakeBackend{})
	if len(m2.backgroundRuns()) != 0 {
		t.Fatal("no shells, no warning")
	}
}

// ---- the agent opens a session for the user (task 2.3) ---------------------

func offerModel(t *testing.T) (*Model, *[]string) {
	t.Helper()
	m, _, ss := shellModel(t, 1)
	var opened []string
	m.sh.open = func(id string) tea.Cmd { opened = append(opened, id); return nil }
	_ = ss
	return m, &opened
}

func TestAgentOpenedSessionOpensTheViewWhenTheEditorIsEmptyAndNoDialogIsOpen(t *testing.T) {
	m, opened := offerModel(t)
	id := m.shellsRunning()[0].ID
	m.shellOffered(ShellOpenMsg{ID: id})
	if len(*opened) != 1 || (*opened)[0] != id || m.toast != "" {
		t.Fatalf("opened %v toast %q", *opened, m.toast)
	}
}

func TestAgentOpenedSessionOnlyToastsWhileTheUserIsTyping(t *testing.T) {
	m, opened := offerModel(t)
	id := m.shellsRunning()[0].ID
	typeText(m, "half a sentence")
	m.shellOffered(ShellOpenMsg{ID: id})
	if len(*opened) != 0 {
		t.Fatal("the view opened over the user's typing")
	}
	if !strings.Contains(m.toast, "agent opened alpha · ctrl+o attach") {
		t.Fatalf("toast %q", m.toast)
	}
	if m.ed.Value() != "half a sentence" {
		t.Fatalf("the draft changed: %q", m.ed.Value())
	}
	// and nothing the user types afterwards went to the session
	typeText(m, " more")
	s, _ := m.sh.mgr.Get(id)
	time.Sleep(200 * time.Millisecond)
	if out := s.Output(shell.Query{}).Text; strings.Contains(out, "more") {
		t.Fatalf("keystrokes reached the session: %q", out)
	}
}

func TestAgentOpenedSessionOnlyToastsWhileADialogIsOpen(t *testing.T) {
	m, opened := offerModel(t)
	id := m.shellsRunning()[0].ID
	pressRun(m, "ctrl+p") // the palette
	if m.dialogs.Len() == 0 {
		t.Fatal("setup: the palette should be open")
	}
	m.shellOffered(ShellOpenMsg{ID: id})
	if len(*opened) != 0 || !strings.Contains(m.toast, "ctrl+o attach") {
		t.Fatalf("opened %v toast %q", *opened, m.toast)
	}
}

func TestWithoutAViewTheOfferIsAToast(t *testing.T) {
	m, _, _ := shellModel(t, 1)
	m.sh.open = nil // no view available
	m.shellOffered(ShellOpenMsg{ID: m.shellsRunning()[0].ID})
	if !strings.Contains(m.toast, "agent opened alpha") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestShellUIAdapterGoesThroughTheMessageQueue(t *testing.T) {
	m := newModel(&fakeBackend{})
	got := make(chan tea.Msg, 1)
	m.send = func(msg tea.Msg) { got <- msg }
	m.ShellUI().AgentOpened("x-y")
	select {
	case msg := <-got:
		if o, ok := msg.(ShellOpenMsg); !ok || o.ID != "x-y" {
			t.Fatalf("%#v", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nothing was sent")
	}
}

// ---- the attach view in the app (task 3.4) --------------------------------

func viewModel(t *testing.T, script string) (*Model, *shell.Session) {
	t.Helper()
	be := &fakeBackend{}
	m := newModel(be)
	m.Resize(100, 30)
	mgr := shell.New(shell.Options{Grace: 400 * time.Millisecond})
	t.Cleanup(mgr.Shutdown)
	m.SetShells(mgr)
	m.sh.frame = 0
	s, err := mgr.Start(shell.Spec{Name: "demo", Command: script, Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return m, s
}

func waitScreen(t *testing.T, m *Model, sub string) {
	t.Helper()
	end := time.Now().Add(6 * time.Second)
	for !strings.Contains(screen(m), sub) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %q on\n%s", sub, screen(m))
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestAttachViewTypedKeysReachTheSessionAndItsOutputIsDrawn(t *testing.T) {
	m, s := viewModel(t, "cat -t")
	cmd := m.openShellView(s.ID())
	if m.sh.view == nil || cmd == nil {
		t.Fatal("the view did not open")
	}
	time.Sleep(200 * time.Millisecond)
	typeText(m, "ls")
	pressRun(m, "enter")
	waitScreen(t, m, "ls")
	waitScreen(t, m, "demo")
	// chat keys are not active: ctrl+p would open the palette, here it goes to the program
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if m.dialogs.Len() != 0 || m.palette {
		t.Fatal("a creampi shortcut fired inside the attach view")
	}
	pressRun(m, "enter")
	waitScreen(t, m, "^P")
	// esc goes to the program too
	pressRun(m, "esc")
	pressRun(m, "enter")
	waitScreen(t, m, "^[")
	if m.sh.view == nil {
		t.Fatal("esc closed the view")
	}
}

func TestAttachViewPasteAndDetach(t *testing.T) {
	m, s := viewModel(t, `printf '\033[?2004h'; cat -v`)
	m.openShellView(s.ID())
	time.Sleep(250 * time.Millisecond)
	m.Update(tea.PasteMsg{Content: "pasted text\n"})
	waitScreen(t, m, "^[[200~pasted text")

	m.Update(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	if m.sh.view != nil {
		t.Fatal("ctrl+] should detach")
	}
	if s.State() == shell.Exited {
		t.Fatal("detaching ended the session")
	}
	if strings.Contains(screen(m), "demo") && strings.Contains(screen(m), "detach (the session keeps running)") {
		t.Fatal("the view is still drawn")
	}
	if len(m.shellsRunning()) != 1 {
		t.Fatal("the session should still be listed running")
	}
	// the keyboard is back with the chat
	typeText(m, "hello")
	if m.ed.Value() != "hello" {
		t.Fatalf("editor %q", m.ed.Value())
	}
}

func TestAttachViewResizesTheSessionWithTheWindow(t *testing.T) {
	m, s := viewModel(t, "sleep 30")
	m.openShellView(s.ID())
	if i := s.Info(); i.Cols != 100 || i.Rows != 28 {
		t.Fatalf("%dx%d", i.Cols, i.Rows)
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	screen(m) // drawing applies the new size
	if i := s.Info(); i.Cols != 120 || i.Rows != 38 {
		t.Fatalf("%dx%d", i.Cols, i.Rows)
	}
}

func TestFrameMessagesAreCoalescedByTheWatcherAndKeepRedrawing(t *testing.T) {
	m, s := viewModel(t, `sleep 0.3; echo first-frame; sleep 0.4; echo second-frame; sleep 30`)
	cmd := m.openShellView(s.ID())
	for _, want := range []string{"first-frame", "second-frame"} {
		done := make(chan tea.Msg, 1)
		go func(c tea.Cmd) { done <- c() }(cmd)
		select {
		case msg := <-done:
			fm, ok := msg.(shellFrameMsg)
			if !ok || fm.id != s.ID() {
				t.Fatalf("%#v", msg)
			}
			_, cmd = m.Update(fm)
		case <-time.After(5 * time.Second):
			t.Fatal("no frame signal")
		}
		_ = want
	}
	waitScreen(t, m, "second-frame")
}

func TestAFloodDoesNotProduceMoreFramesThanTheInterval(t *testing.T) {
	m, s := viewModel(t, `yes flood | head -n 300000; sleep 30`)
	m.sh.frame = 50 * time.Millisecond
	cmd := m.openShellView(s.ID())
	frames := 0
	start := time.Now()
	for time.Since(start) < 1500*time.Millisecond {
		done := make(chan tea.Msg, 1)
		go func(c tea.Cmd) { done <- c() }(cmd)
		select {
		case msg := <-done:
			frames++
			_, cmd = m.Update(msg)
		case <-time.After(3 * time.Second):
			t.Fatal("stalled")
		}
	}
	if frames > 1500/50+3 {
		t.Fatalf("%d redraws in 1.5 s with a 50 ms interval", frames)
	}
	if frames < 5 {
		t.Fatalf("only %d redraws: the view should keep up", frames)
	}
}

func TestOpeningTheViewOfAnUnknownSessionOnlyToasts(t *testing.T) {
	m, _ := viewModel(t, "sleep 5")
	m.openShellView("no-such")
	if m.sh.view != nil || !strings.Contains(m.toast, "no shell session") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestTheAgentOffersASessionAndTheViewOpensWhenTheEditorIsEmpty(t *testing.T) {
	m, s := viewModel(t, "sleep 30")
	m.shellOffered(ShellOpenMsg{ID: s.ID()})
	if m.sh.view == nil {
		t.Fatal("the offered session should open in the view")
	}
	m.closeShellView()
	typeText(m, "typing")
	m.shellOffered(ShellOpenMsg{ID: s.ID()})
	if m.sh.view != nil || !strings.Contains(m.toast, "ctrl+o attach") {
		t.Fatalf("view %v toast %q", m.sh.view != nil, m.toast)
	}
}

// A waiting notice starts an agent turn the moment it is sent, so it must go out
// only after the session switches (memory off, skills off) have been sent to the
// bridge again: otherwise that first turn could carry the memory the user paused.
func TestWaitingNoticesAreFlushedOnlyAfterTheSessionSwitchesAreResent(t *testing.T) {
	be := &fakeBackend{canOverride: true, file: "/s/2026-10-17T09-00-00-000Z_aaaaaaaa-1111-2222-3333-444444444444.jsonl"}
	m := newModel(be)
	m.SetStateDir(t.TempDir())
	if err := m.over.store.SetMemoryOff(be.file, true); err != nil {
		t.Fatal(err)
	}
	var order []string
	m.SetOnHelloSettled(func() { order = append(order, "flush") })
	be.onOverride = func() { order = append(order, "switches") }

	cmd := m.helloEvent(BridgeEvent{Topic: "hello", Data: []byte(`{"sessionFile":"` + be.file + `"}`)})
	if len(order) != 0 {
		t.Fatalf("flushed before the switches were sent: %v", order)
	}
	msg := cmd()
	m.Update(msg)
	if strings.Join(order, ",") != "switches,flush" {
		t.Fatalf("order %v", order)
	}
	// with nothing to re-send, the greeting settles at once
	m2 := newModel(&fakeBackend{})
	flushed := 0
	m2.SetOnHelloSettled(func() { flushed++ })
	m2.helloEvent(BridgeEvent{Topic: "hello", Data: []byte(`{}`)})
	if flushed != 1 {
		t.Fatalf("flushed %d", flushed)
	}
}

// ---- sessions list, commands and keys (task 3.5) ---------------------------

func listModel(t *testing.T) (*Model, []*shell.Session) {
	t.Helper()
	m, _, ss := shellModel(t, 2)
	m.Resize(140, 45)
	m.SetShellAgents(func() map[string]shelltool.Agent {
		a := shelltool.DefaultAgents()
		a["echoer"] = shelltool.Agent{Command: "/bin/echo", Args: []string{"agent-says"}}
		return a
	})
	m.sh.frame = 0
	return m, ss
}

func TestShellsSectionListsNameCommandFolderStateAndLastLine(t *testing.T) {
	m, _, _ := shellModel(t, 0)
	m.Resize(140, 45)
	s, err := m.sh.mgr.Start(shell.Spec{Name: "build", Command: "echo compiling...; echo all done; sleep 30", Cwd: demoDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(sub string) {
		end := time.Now().Add(5 * time.Second)
		for !strings.Contains(sideText(m), sub) {
			if time.Now().After(end) {
				t.Fatalf("no %q in\n%s", sub, sideText(m))
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitFor("all done")
	txt := sideText(m)
	for _, want := range []string{"Shells", "● build", "running", "echo compiling", "demo · all done"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q in\n%s", want, txt)
		}
	}
	_ = s.Terminate
	m.sh.mgr.Kill(s.ID())
	end := time.Now().Add(5 * time.Second)
	for !strings.Contains(sideText(m), "exited") && time.Now().Before(end) {
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(sideText(m), "○ build") || !strings.Contains(sideText(m), "exited") {
		t.Fatalf("an ended session stays listed as exited:\n%s", sideText(m))
	}
}

func TestStatusLineCountsRunningShells(t *testing.T) {
	m, _ := listModel(t)
	if !strings.Contains(screen(m), "$ 2 shells") {
		t.Fatalf("no count in\n%s", screen(m))
	}
	m0 := newModel(&fakeBackend{})
	m0.Resize(140, 45)
	if strings.Contains(screen(m0), "shell") {
		t.Fatal("no count without sessions")
	}
}

func TestSpawnStartsTheAgentFromTheTableWithThePromptAndOpensIt(t *testing.T) {
	m, _ := listModel(t)
	m.cwd = t.TempDir()
	// the command may be nil: echo can exit before this line, and then there is nothing to wait for
	_, ok := m.runLocal("spawn", `echoer "review the diff"`)
	if !ok {
		t.Fatal("/spawn is a local command")
	}
	var spawned *shell.Info
	for _, i := range m.sh.mgr.List() {
		if i.Command == "/bin/echo agent-says review the diff" {
			i := i
			spawned = &i
		}
	}
	if spawned == nil {
		t.Fatalf("not started: %+v", m.sh.mgr.List())
	}
	if m.sh.view == nil || m.sh.view.Sess.ID() != spawned.ID {
		t.Fatal("the spawned session should open in the attach view")
	}
	// no agent name: the whole text is the prompt for the default agent (pi)
	m.closeShellView()
	m.runLocal("spawn", "fix it")
	found := false
	for _, i := range m.sh.mgr.List() {
		found = found || i.Command == "pi fix it"
	}
	if !found {
		t.Fatalf("%+v", m.sh.mgr.List())
	}
	// an unknown agent name is not an agent: it is part of the prompt
	if ok := strings.Contains(m.toast, "no agent"); ok {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestSpawnWithoutArgumentsAsksAndEnterStartsIt(t *testing.T) {
	m, _ := listModel(t)
	m.cwd = t.TempDir()
	m.runLocal("spawn", "")
	if m.followUp != "setinput" {
		t.Fatal("no prompt")
	}
	typeText(m, "echoer hello")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	found := false
	for _, i := range m.sh.mgr.List() {
		found = found || i.Command == "/bin/echo agent-says hello"
	}
	if !found || m.sh.view == nil {
		t.Fatalf("found=%v view=%v", found, m.sh.view != nil)
	}
}

func TestAttachByIdByNameAndNoArgumentOpensTheLatestAndThePaletteAsks(t *testing.T) {
	m, ss := listModel(t)
	m.runLocal("attach", ss[1].ID())
	if m.sh.view == nil || m.sh.view.Sess.ID() != ss[1].ID() {
		t.Fatal("attach by id")
	}
	m.closeShellView()
	m.runLocal("attach", "alpha")
	if m.sh.view == nil || m.sh.view.Sess.ID() != ss[0].ID() {
		t.Fatal("attach by name")
	}
	m.closeShellView()
	m.runLocal("attach", "")
	if m.sh.view == nil || m.sh.view.Sess.ID() != ss[1].ID() {
		t.Fatal("no argument opens the latest running session")
	}
	m.closeShellView()
	// the palette entry asks which one when there are several
	m.chooseAttach()
	if m.picker != "setenum" {
		t.Fatalf("two sessions: the palette entry should ask which: %q", m.picker)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}) // the first listed
	if m.sh.view == nil || m.sh.view.Sess.ID() != ss[0].ID() {
		t.Fatal("the chosen session should open")
	}
	m.closeShellView()
	m.runLocal("attach", "no-such")
	if m.sh.view != nil || !strings.Contains(m.toast, "no shell session") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestCtrlOAttachesTheLatestRunningSession(t *testing.T) {
	m, ss := listModel(t)
	m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if m.sh.view == nil || m.sh.view.Sess.ID() != ss[1].ID() {
		t.Fatal("ctrl+o should open the newest running session")
	}
	m2 := newModel(&fakeBackend{})
	m2.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if !strings.Contains(m2.toast, "no shell sessions") && m2.toast != "" {
		t.Fatalf("toast %q", m2.toast)
	}
}

func TestAltShiftPAsksWhichAgentToSpawn(t *testing.T) {
	m, _ := listModel(t)
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModAlt | tea.ModShift})
	if m.followUp != "setinput" {
		t.Fatalf("alt+shift+p should open the spawn prompt: %q", m.followUp)
	}
}

func TestDismissEndsARunningSessionAfterConfirmationAndRemovesAnExitedOne(t *testing.T) {
	m, ss := listModel(t)
	pid := ss[0].Info().Pid
	cmd, _ := m.runLocal("dismiss", "alpha")
	if cmd != nil && m.picker != "setenum" {
		t.Fatal("a running session needs a confirmation")
	}
	pressRun(m, "enter") // Cancel is the default
	if len(m.sh.mgr.List()) != 2 {
		t.Fatal("cancel dismissed it")
	}
	m.runLocal("dismiss", "alpha")
	pressRun(m, "down")
	_, c := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	run(m, c)
	if len(m.sh.mgr.List()) != 1 || !pidGone(pid) {
		t.Fatalf("after confirming: %d sessions, gone=%v", len(m.sh.mgr.List()), pidGone(pid))
	}
	// an exited one goes without asking
	m.sh.mgr.Kill(ss[1].ID())
	<-ss[1].Done()
	c, _ = m.runLocal("dismiss", ss[1].ID())
	run(m, c)
	if len(m.sh.mgr.List()) != 0 {
		t.Fatalf("%+v", m.sh.mgr.List())
	}
}

func TestSidebarKeysOnAShellEntry(t *testing.T) {
	m, ss := listModel(t)
	// enter on the entry opens the view
	for i, e := range sidebarFlat(m) {
		if e.Ref == "shell:"+ss[0].ID() {
			m.sideSel = i
		}
	}
	m.setFocus(keys.Sidebar)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.sh.view == nil || m.sh.view.Sess.ID() != ss[0].ID() {
		t.Fatal("enter should attach")
	}
	m.closeShellView()
	m.setFocus(keys.Sidebar)
	// x asks before ending a running session
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if m.picker != "setenum" {
		t.Fatalf("x should ask: %q", m.picker)
	}
	pressRun(m, "esc")
	// T takes over: the command is an Exec
	m.setFocus(keys.Sidebar)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'T', Text: "T"})
	if cmd == nil {
		t.Fatal("T should start a takeover")
	}
}

func TestTakeoverDoneToasts(t *testing.T) {
	m, ss := listModel(t)
	m.takeoverDone(shellTakeoverDoneMsg{id: ss[0].ID()})
	if !strings.Contains(m.toast, "detached from alpha") {
		t.Fatalf("%q", m.toast)
	}
	m.takeoverDone(shellTakeoverDoneMsg{id: ss[0].ID(), exited: true})
	if !strings.Contains(m.toast, "alpha exited") {
		t.Fatalf("%q", m.toast)
	}
}

func TestKeyTableListsTheShellKeys(t *testing.T) {
	var ids []string
	for _, a := range keys.Table() {
		ids = append(ids, a.ID)
	}
	all := strings.Join(ids, ",")
	for _, want := range []string{"shell.attach", "shell.spawn", "shell.dismiss", "shell.takeover"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func sidebarFlat(m *Model) []sidebar.Entry { return sidebar.Flat(m.sideData()) }

// demoDir makes a folder named "demo" so the list shows a known folder name.
func demoDir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "demo")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

// Found by a stack overflow in a test: once a session had exited, its closed Done
// channel made every wait for a frame return at once, so the view re-armed itself
// forever.
func TestViewOfAnExitedSessionDoesNotKeepRedrawing(t *testing.T) {
	m, s := viewModel(t, "echo bye; exit 1")
	<-s.Done()
	if cmd := m.openShellView(s.ID()); cmd != nil {
		t.Fatal("an exited session needs no frame loop")
	}
	// a session that exits while the view is open gets one last frame and then stops
	m2, s2 := viewModel(t, "sleep 0.4")
	cmd := m2.openShellView(s2.ID())
	frames := 0
	for cmd != nil && frames < 50 {
		msg := cmd()
		frames++
		_, cmd = m2.Update(msg)
	}
	if frames >= 50 {
		t.Fatal("the frame loop never ended")
	}
	if !strings.Contains(screen(m2), "exited") {
		t.Fatalf("the last frame should show the exit:\n%s", screen(m2))
	}
}

func TestShellsSectionAndStatusLineGolden(t *testing.T) {
	m, _, _ := shellModel(t, 0)
	m.Resize(120, 40)
	dir := demoDir(t)
	run1, err := m.sh.mgr.Start(shell.Spec{Name: "devserver", Command: "echo 'listening on :3000'; sleep 60", Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	done, err := m.sh.mgr.Start(shell.Spec{Name: "lint", Command: "echo 'lint failed: 3 problems'; exit 2", Cwd: dir})
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(6 * time.Second)
	for time.Now().Before(end) {
		if run1.Info().LastLine != "" && done.State() == shell.Exited && done.Info().LastLine != "" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	time.Sleep(450 * time.Millisecond) // the list keeps a last line for a moment: let it refresh
	txt := sideText(m)
	var lines []string
	for _, ln := range strings.Split(txt, "\n") {
		if strings.Contains(ln, "Shells") || strings.Contains(ln, "devserver") || strings.Contains(ln, "lint") ||
			strings.Contains(ln, "echo ") || strings.Contains(ln, "demo ·") || strings.Contains(ln, "exit 2") {
			lines = append(lines, strings.TrimRight(ln, " "))
		}
	}
	status := ""
	for _, ln := range strings.Split(screen(m), "\n") {
		if strings.Contains(ln, "shell") && strings.Contains(ln, "$") {
			status = strings.TrimSpace(strings.SplitN(ln, "│", 2)[0])
		}
	}
	golden.RequireEqual(t, []byte(strings.Join(lines, "\n")+"\n--- status line ---\n"+status+"\n"))
}

func TestTypingATakeoverCommandAndEnterRunsItInsteadOfCompletingSomethingElse(t *testing.T) {
	m, _ := listModel(t)
	typeCmd(m, "/takeover")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.ed.Value() != "" {
		t.Fatalf("the command was not run, the editor still holds %q", m.ed.Value())
	}
	if cmd == nil && m.picker != "setenum" {
		t.Fatal("two sessions: /takeover should ask which one")
	}
}

// maskPathLines makes a golden independent of the temporary folder: in the right
// (detail) pane of a window, a line that holds a path is replaced, and the pane's
// wrapped continuation lines of that path go with it.
func maskPathLines(txt string) string {
	pathy := regexp.MustCompile(`(/home|\.cache|agent-|tmp/|Test[A-Za-z]+\d+|node_modules|SKILL\.md|mcp\.json|<agent>|<project>|<memory>|/001|/002|/003)`)
	var out []string
	for _, ln := range strings.Split(txt, "\n") {
		parts := strings.Split(ln, " │ ")
		if len(parts) >= 2 {
			right := strings.TrimSuffix(parts[len(parts)-1], "│")
			if pathy.MatchString(right) {
				ln = strings.Join(parts[:len(parts)-1], " │ ") + " │ <path>"
			}
		}
		out = append(out, strings.TrimRight(ln, " ")) // widths of the padding depend on the text
	}
	return strings.Join(out, "\n")
}
