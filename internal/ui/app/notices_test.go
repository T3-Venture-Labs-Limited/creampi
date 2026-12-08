package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/images"
)

func ansiWidth(s string) int { return ansi.StringWidth(s) }

func goldenCheck(t *testing.T, s string) { t.Helper(); golden.RequireEqual(t, []byte(s)) }

// kept lists the notices the transcript holds, as "level text" (with " ×N" for a repeat).
func kept(m *Model) []string {
	var out []string
	for _, a := range m.ntf.list {
		s := a.level + " " + a.text
		if a.count > 1 {
			s += fmt.Sprintf(" ×%d", a.count)
		}
		out = append(out, s)
	}
	return out
}

func hasNotice(m *Model, text string) bool {
	for _, k := range kept(m) {
		if strings.Contains(k, text) {
			return true
		}
	}
	return false
}

func notifyOf(level, text string) PiEvent {
	b, _ := json.Marshal(map[string]any{"id": fmt.Sprintf("n%d", len(text)), "method": "notify", "message": text, "notifyType": level})
	return ev("extension_ui_request", string(b))
}

// ---- task 8.2: notices are rows in the transcript ----

// inAChat is a model past its first message, where a toast is the only sign of a notice
// that arrives while the user is looking elsewhere.
func inAChat(m *Model) *Model {
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"hi"}]}}`))
	return m
}

func TestFourNoticesAreAllKeptInOrderAndOnlyTheWarningAndErrorToast(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(120, 40)
	var toasts []string
	for _, n := range []struct{ level, text string }{
		{"info", "Ponytail loaded: full"},
		{"warning", "Warning: pi-extension-manager: updates-available=7"},
		{"info", "No active OpenSpec changes"},
		{"error", "Failed to reach the langfuse host"},
	} {
		m.Update(notifyOf(n.level, n.text))
		toasts = append(toasts, m.toast+"|"+m.toastKind)
	}
	want := []string{
		"info Ponytail loaded: full",
		"warning Warning: pi-extension-manager: updates-available=7",
		"info No active OpenSpec changes",
		"error Failed to reach the langfuse host",
	}
	if got := kept(m); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("kept:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// an info notice leaves the toast as it was; a warning and an error set it
	if toasts[0] != "|" || !strings.HasSuffix(toasts[1], "|warning") || !strings.HasPrefix(toasts[1], "Warning: pi-extension-manager") ||
		!strings.HasSuffix(toasts[2], "|warning") || !strings.HasSuffix(toasts[3], "|error") {
		t.Fatalf("toasts %q", toasts)
	}
}

func TestANoticeOutlivesItsToast(t *testing.T) {
	m, _ := clockModel()
	inAChat(m)
	m.Resize(120, 40)
	m.Update(notifyOf("warning", "7 extension updates available"))
	if m.toast == "" {
		t.Fatal("setup: a warning toasts")
	}
	m.Update(toastExpire{m.toastID})
	if m.toast != "" {
		t.Fatalf("the toast should have gone: %q", m.toast)
	}
	if !hasNotice(m, "7 extension updates available") {
		t.Fatal("the notice must stay in the transcript")
	}
}

func TestTheSameNoticeAgainIsCountedAndMovesToTheNewest(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	for i := 0; i < 3; i++ {
		m.Update(notifyOf("warning", "cwd is too large"))
	}
	if got := kept(m); len(got) != 1 || got[0] != "warning cwd is too large ×3" {
		t.Fatalf("kept %q", got)
	}
	m.Update(notifyOf("info", "something else"))
	m.Update(notifyOf("warning", "cwd is too large"))
	if got := kept(m); len(got) != 2 || got[1] != "warning cwd is too large ×4" {
		t.Fatalf("a repeat is counted, wherever the first one is: %q", got)
	}
	// the same text at another level is another notice
	m.Update(notifyOf("error", "cwd is too large"))
	if got := kept(m); len(got) != 3 {
		t.Fatalf("level matters: %q", got)
	}
}

func TestNoticesStayOutOfTheChatAndLoseTheirColourCodes(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.Resize(100, 40)
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"hi"}]}}`))
	m.Update(notifyOf("warning", "\x1b[33m"+strings.Repeat("word ", 50)+"\x1b[0m"))
	m.Update(toastExpire{m.toastID})
	if strings.Contains(screen(m), "word word word word") {
		t.Fatalf("a notice is not a chat row:\n%s", screen(m))
	}
	if got := kept(m); len(got) != 1 || strings.Contains(got[0], "\x1b") {
		t.Fatalf("kept %q", got)
	}
}

func TestTheStartScreenCountsNoticesSoItDoesNotAlsoToastThem(t *testing.T) {
	m := landingWith(t, 120, 40, [2]string{"warning", "cwd is too large"})
	if m.toast != "" {
		t.Fatalf("the start screen already says there is one: toast %q", m.toast)
	}
	if !hasNotice(m, "cwd is too large") || !strings.Contains(screen(m), "1 notification") || strings.Contains(screen(m), "cwd is too large") {
		t.Fatalf("kept and counted, not shown:\n%s", screen(m))
	}
}

func TestCreampisOwnConfirmationsStayToastsAndAreNotKept(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.showToast("copied")
	if m.toast != "copied" || len(kept(m)) != 0 {
		t.Fatalf("toast %q kept %q", m.toast, kept(m))
	}
}

// ---- task 8.3: notices on the start screen ----

func landingWith(t *testing.T, w, h int, notes ...[2]string) *Model {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.cwd = "/home/me/work"
	m.Resize(w, h)
	for _, n := range notes {
		m.Update(notifyOf(n[0], n[1]))
	}
	return m
}

func TestNoticesDoNotEndTheStartScreenAndAreCountedOnIt(t *testing.T) {
	m := landingWith(t, 120, 40,
		[2]string{"info", "Ponytail loaded: full"},
		[2]string{"warning", "Warning: pi-extension-manager: updates-available=7"},
		[2]string{"warning", "Warning: (fff): Your cwd is too large"})
	if !m.showLanding() {
		t.Fatal("notices are not messages: the start screen stays")
	}
	out := screen(m)
	for _, want := range []string{"resume a session", "◆ 3 notifications", "/notifications"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q on the start screen:\n%s", want, out)
		}
	}
}

func TestTheStartScreenWithNoticesGoldenAt120x40And60x15(t *testing.T) {
	for _, sz := range [][2]int{{120, 40}, {60, 15}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m := landingWith(t, sz[0], sz[1],
				[2]string{"info", "Ponytail loaded: full"},
				[2]string{"warning", "Warning: pi-extension-manager: updates-available=7"},
				[2]string{"warning", "Warning: (fff): Your cwd (/home/me) is too large. Indexing will take additional time and resources."})
			out := screen(m)
			lines := strings.Split(out, "\n")
			if len(lines) != sz[1] {
				t.Fatalf("%d rows, want %d", len(lines), sz[1])
			}
			for i, ln := range lines {
				if w := ansiWidth(ln); w > sz[0] {
					t.Fatalf("row %d is %d wide: %q", i, w, ln)
				}
			}
			goldenCheck(t, out)
		})
	}
}

func TestTheFirstMessageLeavesTheNoticesInTheList(t *testing.T) {
	m := landingWith(t, 120, 40, [2]string{"info", "Ponytail loaded: full"}, [2]string{"warning", "cwd is too large"})
	m.Update(ev("agent_start", `{}`))
	m.Update(ev("message_start", `{"message":{"role":"user","content":[{"type":"text","text":"first words"}]}}`))
	out := screen(m)
	if strings.Contains(out, "Ponytail loaded") || !strings.Contains(out, "◆ 2") {
		t.Fatalf("the notices are counted in the header, not in the chat:\n%s", out)
	}
	if got := kept(m); len(got) != 2 {
		t.Fatalf("kept %q", got)
	}
}

func TestSessionFactsComeFromMessagesNotFromNotices(t *testing.T) {
	m := landingWith(t, 120, 40, [2]string{"warning", "something to know"})
	if t0 := m.sideData().Title; t0 != "" {
		t.Fatalf("a notice must not become the session title: %q", t0)
	}
	if len(m.ed.History()) != 0 {
		t.Fatalf("a notice must not enter the prompt history: %q", m.ed.History())
	}
}

// ---- task 8.4: startup problems ----

func TestAStartupNoticeIsKeptOnceEvenWhenAReloadReportsItAgain(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(120, 40)
	msg := NoticeMsg{Level: "warning", Text: `Extension package "/p/package.json": Host-provided extension packages must be declared in peerDependencies`}
	m.Update(msg)
	m.Update(notifyOf("info", "between")) // something else arrives in the meantime
	m.Update(msg)                         // Pi was reloaded and says it again
	n := 0
	for _, k := range kept(m) {
		if strings.Contains(k, "Host-provided") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("the package warning is in the chat %d times: %q", n, kept(m))
	}
	if !strings.HasPrefix(kept(m)[0], "warning ") {
		t.Fatalf("level kept: %q", kept(m))
	}
}

func TestTwoSkillsWithTheSameNameRaiseOneWarningNamingBothFiles(t *testing.T) {
	agent := t.TempDir()
	for _, d := range []string{"skills/one/dup", "skills/two/dup"} {
		p := filepath.Join(agent, d, "SKILL.md")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("---\nname: dup\ndescription: a duplicate\n---\nbody\n"), 0o600)
	}
	os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{"skills":["`+filepath.Join(agent, "skills/one")+`","`+filepath.Join(agent, "skills/two")+`"]}`), 0o600)
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(120, 40)
	m.SetAgentDir(agent)
	m.home = t.TempDir()
	msg := m.checkSkillCollisions()()
	for i := 0; i < 2; i++ { // the second check (after Apply) must not repeat the notice
		_, cmd := m.Update(msg)
		run(m, cmd)
	}
	if !m.skillInvOK || len(m.skillInv.Skills) == 0 {
		t.Fatalf("the scan also gives the sidebar its skill totals: %+v", m.skillInv)
	}
	got := kept(m)
	if len(got) != 1 || !strings.HasPrefix(got[0], "warning Skill \"dup\" is defined twice") ||
		!strings.Contains(got[0], "skills/one/dup/SKILL.md") || !strings.Contains(got[0], "skills/two/dup/SKILL.md") {
		t.Fatalf("kept %q", got)
	}
	if strings.Index(got[0], "using") > strings.Index(got[0], "skipping") || !strings.Contains(got[0][strings.Index(got[0], "using"):strings.Index(got[0], "skipping")], "one") {
		t.Fatalf("it should say which file is used and which is skipped: %q", got[0])
	}
}

func TestNoCollisionMeansNoNotice(t *testing.T) {
	agent := t.TempDir()
	p := filepath.Join(agent, "skills", "solo", "SKILL.md")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("---\nname: solo\ndescription: one\n---\nbody\n"), 0o600)
	os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{"skills":["`+filepath.Join(agent, "skills")+`"]}`), 0o600)
	m := newModel(&fakeBackend{})
	m.SetAgentDir(agent)
	m.home = t.TempDir()
	m.Update(m.checkSkillCollisions()())
	if len(kept(m)) != 0 {
		t.Fatalf("kept %q", kept(m))
	}
}

// ---- task 8.6: thumbnails that are off say why, once, when a picture is attached ----

func TestAttachingAPictureWithThumbnailsOffSaysWhyOnceAsANotice(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.SetImageHint("pictures show as markers: set `allow-passthrough on` in tmux to see thumbnails")
	if len(kept(m)) != 0 {
		t.Fatal("nothing is said before a picture is attached")
	}
	img := images.Image{Name: "a.png", W: 10, H: 10}
	m.Update(attachedMsg{img: img})
	got := kept(m)
	if len(got) != 1 || !strings.HasPrefix(got[0], "warning pictures show as markers") {
		t.Fatalf("kept %q", got)
	}
	m.Update(attachedMsg{img: img})
	if len(kept(m)) != 1 {
		t.Fatalf("it is said once: %q", kept(m))
	}
}

func TestNoNoticeWhenThumbnailsAreOn(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Update(attachedMsg{img: images.Image{Name: "a.png", W: 10, H: 10}})
	if len(kept(m)) != 0 {
		t.Fatalf("kept %q", kept(m))
	}
}

// ---- the profile is shown ----

func TestTheStartScreenAndWindowTitleNameAProfileButNotTheDefault(t *testing.T) {
	m := landingWith(t, 120, 40)
	m.SetProfile("pi-dev")
	out := screen(m)
	if !strings.Contains(out, "profile pi-dev") {
		t.Fatalf("the start screen:\n%s", out)
	}
	if ln := strings.Split(out, "\n"); !strings.Contains(strings.Join(ln, " "), "/home/me/work") {
		t.Fatal("setup: the folder is shown")
	}
	if title := m.View().WindowTitle; title != "creampi · pi-dev" {
		t.Fatalf("title %q", title)
	}
	m.sessionName = "refactor"
	if title := m.View().WindowTitle; title != "creampi · pi-dev — refactor" {
		t.Fatalf("title %q", title)
	}

	def := landingWith(t, 120, 40)
	def.SetProfile("default")
	if strings.Contains(screen(def), "profile ") || def.View().WindowTitle != "creampi" {
		t.Fatalf("the default profile says nothing:\n%s\n%q", screen(def), def.View().WindowTitle)
	}
}

func TestTheProfileLineSurvivesASmallScreen(t *testing.T) {
	m := landingWith(t, 60, 15)
	m.SetProfile("pi-writing")
	if !strings.Contains(screen(m), "profile pi-writing") {
		t.Fatalf("%s", screen(m))
	}
	if got := len(strings.Split(screen(m), "\n")); got != 15 {
		t.Fatalf("%d rows", got)
	}
}

func TestTheStartScreenWithAProfileGolden(t *testing.T) {
	for _, sz := range [][2]int{{120, 40}, {60, 15}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m := landingWith(t, sz[0], sz[1])
			m.SetProfile("pi-dev")
			goldenCheck(t, screen(m))
		})
	}
}

// ---- /notifications ----

func TestNotificationsWindowListsNewestFirstCopiesOneOrAllAndClearsTheCount(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(120, 40)
	m.Update(notifyOf("info", "Ponytail loaded: full"))
	m.Update(notifyOf("warning", `Skill "dup" is defined twice`))
	if m.notificationsBadge() == "" || !strings.Contains(screen(m), "◆ 2") {
		t.Fatalf("the header counts the unread:\n%s", screen(m))
	}
	var copied string
	m.copier = clip.Copier{LookPath: func(string) (string, error) { return "/bin/wl-copy", nil }, Run: func(_ string, _ []string, in string) error { copied = in; return nil }}
	m.setClip = func(string) tea.Cmd { return nil }
	m.openNotifications()
	if m.ntf.unread() != 0 || strings.Contains(screen(m), "◆ 2") {
		t.Fatal("opening the list marks everything read")
	}
	out := screen(m)
	if a, b := strings.Index(out, "defined twice"), strings.Index(out, "Ponytail loaded"); a < 0 || b < 0 || a > b {
		t.Fatalf("newest first:\n%s", out)
	}
	pressRun(m, "y")
	if copied != `[warning] Skill "dup" is defined twice` {
		t.Fatalf("y copied %q", copied)
	}
	pressRun(m, "j")
	pressRun(m, "y")
	if copied != "[info] Ponytail loaded: full" {
		t.Fatalf("j then y copied %q", copied)
	}
	pressRun(m, "Y")
	if copied != "[warning] Skill \"dup\" is defined twice\n\n[info] Ponytail loaded: full" {
		t.Fatalf("Y copied %q", copied)
	}
	pressRun(m, "esc")
	m.Update(notifyOf("error", "boom"))
	if !strings.Contains(m.notificationsBadge(), "◆ 1") {
		t.Fatalf("a new one counts again: %q", m.notificationsBadge())
	}
}

func TestNotificationsIsASlashCommandAndAPaletteEntry(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(120, 40)
	m.Update(notifyOf("info", "hello there"))
	m.ed.SetValue("/notifications")
	pressRun(m, "enter")
	if m.picker != "notifications" || !strings.Contains(screen(m), "hello there") {
		t.Fatalf("picker %q:\n%s", m.picker, screen(m))
	}
	found := false
	for _, e := range m.paletteEntries(0, "notif") {
		found = found || e.label == "Notifications"
	}
	if !found {
		t.Fatal("the commands dialog lists it")
	}
}

func TestTheSidebarCountsUnreadNotificationsAndTheLineOpensThem(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(140, 50)
	m.Update(notifyOf("warning", "one"))
	m.Update(notifyOf("info", "two"))
	if !strings.Contains(sideText(m), "◆ 2 notifications") {
		t.Fatalf("sidebar:\n%s", sideText(m))
	}
	if cmd, ok := m.openSideRef("view:notifications"); !ok || cmd != nil || m.picker != "notifications" {
		t.Fatalf("the line opens the window: ok %v picker %q", ok, m.picker)
	}
	if strings.Contains(sideText(m), "notifications") {
		t.Fatal("read: the line goes")
	}
}

func TestNotificationsBadgeCountsEntriesAndTakesTheColourOfTheUnreadOnly(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(120, 40)
	m.Update(notifyOf("error", "boom"))
	m.Update(notifyOf("info", "hello"))
	m.openNotifications()
	pressRun(m, "esc")
	m.Update(notifyOf("info", "hello"))
	m.Update(notifyOf("info", "hello"))
	if got := ansi.Strip(m.notificationsBadge()); got != "◆ 1" || m.notificationsWorst() != "info" {
		t.Fatalf("one entry came again (twice): badge %q worst %q", got, m.notificationsWorst())
	}
}

func TestNotificationsSearchTypesYAndCopiesTheFilteredRowAndKeepsTheHighlightWhenOneArrives(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(120, 40)
	var copied string
	m.copier = clip.Copier{LookPath: func(string) (string, error) { return "/bin/wl-copy", nil }, Run: func(_ string, _ []string, in string) error { copied = in; return nil }}
	m.setClip = func(string) tea.Cmd { return nil }
	for _, s := range []string{"alpha", "yellow", "beta"} {
		m.Update(notifyOf("info", s))
	}
	m.openNotifications()
	searchText(m, "y")
	if top := m.dialogs.Top(); top.Filter != "y" || copied != "" {
		t.Fatalf("y while searching is text: filter %q copied %q", top.Filter, copied)
	}
	pressRun(m, "esc") // leaves the search, keeps the filter
	pressRun(m, "y")
	if copied != "[info] yellow" {
		t.Fatalf("copied %q", copied)
	}
	pressRun(m, "esc") // clears the filter
	pressRun(m, "j")   // yellow (beta, yellow, alpha)
	m.Update(notifyOf("info", "gamma"))
	pressRun(m, "y")
	if copied != "[info] yellow" || m.ntf.unread() != 0 {
		t.Fatalf("the highlight follows its entry: copied %q unread %d", copied, m.ntf.unread())
	}
}

func TestAnExtensionQuestionOverTheNotificationsWindowKeepsItsRowsAndItsLetters(t *testing.T) {
	m := inAChat(newModel(&fakeBackend{}))
	m.Resize(120, 40)
	m.Update(notifyOf("info", "first"))
	m.openNotifications()
	openExt(t, m, `{"id":"q1","method":"input","title":"Name?"}`)
	skipGrace(m)
	m.Update(notifyOf("info", "second"))
	typeText(m, "yY")
	top := m.dialogs.Top()
	if top.Text != "yY" || m.ntf.unread() != 1 {
		t.Fatalf("the question owns the keys: text %q unread %d", top.Text, m.ntf.unread())
	}
}
