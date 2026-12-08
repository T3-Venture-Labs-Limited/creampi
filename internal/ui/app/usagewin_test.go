package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/usage"
)

var usageNow = time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

// fakeProv is a provider whose answer the test controls.
type fakeProv struct {
	id, name string
	res      usage.Result
	gate     chan struct{} // when set, the load waits for it: a slow provider
	calls    *int
}

func (f fakeProv) prov() usageProv {
	return usageProv{id: f.id, name: f.name, console: "https://console.test/" + f.id, load: func(ctx context.Context) usage.Result {
		if f.calls != nil {
			*f.calls++
		}
		if f.gate != nil {
			select {
			case <-f.gate:
			case <-ctx.Done():
			}
		}
		return f.res
	}}
}

func ok(id, name string, ws ...usage.Window) usage.Result {
	return usage.Result{State: usage.CredReady, Report: usage.Report{ID: id, Name: name, Windows: ws}}
}

func win(name string, pct float64, resets time.Duration) usage.Window {
	w := usage.Window{Name: name, Percent: pct, HasPercent: true}
	if resets != 0 {
		w.ResetsAt = usageNow.Add(resets)
	}
	return w
}

func usageRig(t *testing.T, w, h int, provs ...fakeProv) *Model {
	t.Helper()
	m := newModel(&fakeBackend{})
	m.Resize(w, h)
	m.now = func() time.Time { return usageNow }
	conversation(m, 2)
	for _, p := range provs {
		m.usageProvs = append(m.usageProvs, p.prov())
	}
	return m
}

func openUsageAndSettle(m *Model) {
	run(m, m.openUsage())
	m.Render()
}

func threeProviders() []fakeProv {
	return []fakeProv{
		{id: "anthropic", name: "Claude", res: ok("anthropic", "Claude", win("5-hour", 3, 2*time.Hour+10*time.Minute), win("Weekly", 5, 6*24*time.Hour+11*time.Hour))},
		{id: "openai-codex", name: "ChatGPT", res: func() usage.Result {
			r := ok("openai-codex", "ChatGPT", win("5-hour", 74, 50*time.Minute), win("Weekly", 12.5, 3*24*time.Hour))
			r.Report.Plan = "plus"
			return r
		}()},
		{id: "openrouter", name: "OpenRouter", res: func() usage.Result {
			r := ok("openrouter", "OpenRouter", usage.Window{Name: "Key limit", Percent: 25.5, HasPercent: true, Detail: "$25.50 of $100.00 · $74.50 left · resets monthly"})
			r.Report.Lines = []string{"credits: $74.75 left ($100.50 bought, $25.75 used)"}
			return r
		}()},
	}
}

func TestTwoSubscriptionsAndOpenRouterAllShowTheirLimits(t *testing.T) {
	m := usageRig(t, 100, 30, threeProviders()...)
	openUsageAndSettle(m)
	if m.mode().Name != "USAGE" {
		t.Fatalf("mode %s", m.mode().Name)
	}
	out := screen(m)
	for _, want := range []string{"Claude", "ChatGPT", "plus", "OpenRouter", "5-hour", "Weekly", "3%", "5%", "74%", "resets in 2h 10m", "resets in 6d 11h", "resets in 50m", "$25.50 of $100.00", "$74.50 left", "resets monthly", "credits: $74.75 left"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "█") || !strings.Contains(out, "░") {
		t.Error("no bars")
	}
}

func TestAProviderWithoutAReadingSaysSoAndGivesItsConsole(t *testing.T) {
	provs := []fakeProv{{id: "github-copilot", name: "GitHub Copilot", res: usage.Result{State: usage.CredReady, Report: usage.Report{ID: "github-copilot", Name: "GitHub Copilot", Note: "usage not available here", Console: "https://github.com/settings/copilot"}}}}
	m := usageRig(t, 100, 30, provs...)
	openUsageAndSettle(m)
	out := screen(m)
	if !strings.Contains(out, "usage not available here") || !strings.Contains(out, "https://github.com/settings/copilot") {
		t.Errorf("\n%s", out)
	}
}

func TestASlowProviderDoesNotHoldBackTheOthersOrTheKeys(t *testing.T) {
	gate := make(chan struct{})
	provs := threeProviders()
	provs[1].gate = gate
	m := usageRig(t, 100, 30, provs...)
	cmd := m.openUsage()
	// the fast ones answer; ChatGPT is still waiting, so its command is held back
	slow := settleFast(m, cmd)
	if len(slow) != 1 {
		t.Fatalf("%d providers were slow, want 1", len(slow))
	}
	out := screen(m)
	if !strings.Contains(out, "Claude") || !strings.Contains(out, "3%") || !strings.Contains(out, "OpenRouter") {
		t.Errorf("the fast providers must show:\n%s", out)
	}
	if !strings.Contains(out, "ChatGPT") || !strings.Contains(out, "loading…") {
		t.Errorf("the slow one must show as loading:\n%s", out)
	}
	pressRun(m, "j") // keys keep working
	pressRun(m, "k")
	if m.us == nil {
		t.Fatal("the window closed")
	}
	close(gate)
	run(m, slow[0])
	if out := screen(m); strings.Contains(out, "loading…") || !strings.Contains(out, "74%") {
		t.Errorf("after it answers:\n%s", out)
	}
}

// settleFast runs a command and feeds back every message that arrives within a moment. A command
// that is still waiting is returned, to be finished by the test later. Batches are opened.
func settleFast(m *Model, cmd tea.Cmd) (slow []tea.Cmd) {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				slow = append(slow, settleFast(m, c)...)
			}
			return slow
		}
		_, next := m.Update(msg)
		return append(slow, settleFast(m, next)...)
	case <-time.After(300 * time.Millisecond):
		return []tea.Cmd{func() tea.Msg { return <-done }}
	}
}

func TestNotSignedInAnywhereSaysNothingToShowAndPointsToLogin(t *testing.T) {
	provs := []fakeProv{{id: "anthropic", name: "Claude", res: usage.Result{State: usage.CredNone}}, {id: "xai", name: "xAI", res: usage.Result{State: usage.CredNone}}}
	m := usageRig(t, 100, 30, provs...)
	openUsageAndSettle(m)
	out := screen(m)
	if !strings.Contains(out, "Nothing to show") || !strings.Contains(out, "/login") || strings.Contains(out, "Claude") {
		t.Errorf("\n%s", out)
	}
}

func TestEachProviderFailsOnItsOwn(t *testing.T) {
	provs := []fakeProv{
		{id: "anthropic", name: "Claude", res: usage.Result{State: usage.CredExpired, Err: usage.ErrExpired}},
		{id: "openai-codex", name: "ChatGPT", res: usage.Result{State: usage.CredReady, Err: usage.ErrUnreadable}},
		{id: "xai", name: "xAI", res: usage.Result{State: usage.CredReady, Err: usage.ErrTimeout}},
		{id: "openrouter", name: "OpenRouter", res: ok("openrouter", "OpenRouter", win("Key limit", 10, 0))},
	}
	m := usageRig(t, 100, 30, provs...)
	openUsageAndSettle(m)
	out := screen(m)
	for _, want := range []string{"sign-in expired: /login", "could not read usage", "timed out", "10%"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q is missing:\n%s", want, out)
		}
	}
}

func TestReopeningShowsKeptResultsAtOnceAndRefreshesInTheBackground(t *testing.T) {
	calls := 0
	provs := threeProviders()
	provs[0].calls = &calls
	m := usageRig(t, 100, 30, provs...)
	openUsageAndSettle(m)
	if calls != 1 {
		t.Fatalf("first open: %d calls", calls)
	}
	pressRun(m, "esc")
	if m.us != nil {
		t.Fatal("esc must close it")
	}
	// reopen 20 seconds later: the kept results are fresh, nothing is asked again
	usageNowShift(m, 20*time.Second)
	run(m, m.openUsage())
	if calls != 1 {
		t.Errorf("fresh results were refreshed: %d calls", calls)
	}
	pressRun(m, "esc")
	// reopen 2 minutes later: the kept results show at once, with their age, and a refresh starts
	usageNowShift(m, 2*time.Minute)
	cmd := m.openUsage()
	out := screen(m)
	if !strings.Contains(out, "3%") || !strings.Contains(out, "2m ago") && !strings.Contains(out, "m ago") {
		t.Errorf("kept results must show at once with their age:\n%s", out)
	}
	if !strings.Contains(out, "refreshing…") {
		t.Errorf("the background refresh is not marked:\n%s", out)
	}
	run(m, cmd)
	if calls != 2 {
		t.Errorf("the stale result was not refreshed: %d calls", calls)
	}
	if out := screen(m); strings.Contains(out, "refreshing…") || strings.Contains(out, "m ago") {
		t.Errorf("after the refresh:\n%s", out)
	}
}

func usageNowShift(m *Model, d time.Duration) {
	base := m.now()
	m.now = func() time.Time { return base.Add(d) }
}

func TestAFailedRefreshKeepsTheOlderReadingAndSaysWhy(t *testing.T) {
	good := ok("anthropic", "Claude", win("5-hour", 3, time.Hour))
	f := fakeProv{id: "anthropic", name: "Claude", res: good}
	m := usageRig(t, 100, 30, f)
	openUsageAndSettle(m)
	m.usageProvs[0] = fakeProv{id: "anthropic", name: "Claude", res: usage.Result{State: usage.CredReady, Err: usage.ErrTimeout}}.prov()
	run(m, m.usageRefresh(true))
	out := screen(m)
	if !strings.Contains(out, "3%") || !strings.Contains(out, "refresh failed: timed out") {
		t.Errorf("\n%s", out)
	}
}

func TestRRefreshesEverythingAndEscCloses(t *testing.T) {
	calls := 0
	provs := threeProviders()
	provs[0].calls = &calls
	m := usageRig(t, 100, 30, provs...)
	openUsageAndSettle(m)
	pressRun(m, "r")
	if calls != 2 {
		t.Errorf("r must ask again at once even for fresh results: %d calls", calls)
	}
	pressRun(m, "esc")
	if m.us != nil || m.mode().Name == "USAGE" {
		t.Error("esc closes the window")
	}
}

func TestAResultThatArrivesAfterTheWindowClosedIsStillKept(t *testing.T) {
	gate := make(chan struct{})
	provs := threeProviders()[:1]
	provs[0].gate = gate
	m := usageRig(t, 100, 30, provs...)
	cmd := m.openUsage()
	pressRun(m, "esc")
	close(gate)
	run(m, cmd)
	run(m, m.openUsage())
	if out := screen(m); !strings.Contains(out, "3%") {
		t.Errorf("\n%s", out)
	}
}

func TestSlashUsageIsLocalAndNothingReachesPi(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	m.Resize(100, 30)
	m.usageProvs = []usageProv{fakeProv{id: "anthropic", name: "Claude", res: usage.Result{State: usage.CredNone}}.prov()}
	submitLine(m, "/usage")
	if m.us == nil || len(sentToPi(be)) != 0 || m.ed.Value() != "" {
		t.Errorf("open %v, sent %v, prompt %q", m.us != nil, sentToPi(be), m.ed.Value())
	}
	pressRun(m, "esc")
	run(m, m.runAction("usage", "", "Usage"))
	if m.us == nil {
		t.Error("the palette action must open it")
	}
}

func TestUsageBeatsAPiCommandOfTheSameName(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	m.Resize(100, 30)
	m.usageProvs = []usageProv{fakeProv{id: "x", name: "X", res: usage.Result{State: usage.CredNone}}.prov()}
	m.commands = append(m.commands, pi.Command{Name: "usage", Source: "extension"})
	submitLine(m, "/usage")
	if m.us == nil || len(sentToPi(be)) != 0 {
		t.Errorf("open %v sent %v", m.us != nil, sentToPi(be))
	}
}

func TestTheWindowScrollsWhenItIsTallerThanTheScreen(t *testing.T) {
	var provs []fakeProv
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("p%d", i)
		provs = append(provs, fakeProv{id: id, name: "Provider " + id, res: ok(id, "Provider "+id, win("5-hour", float64(i*10), time.Hour), win("Weekly", 5, 24*time.Hour))})
	}
	m := usageRig(t, 100, 20, provs...)
	openUsageAndSettle(m)
	out := screen(m)
	if !strings.Contains(out, "↓ more") || strings.Contains(out, "Provider p7") {
		t.Errorf("a tall list is cut with a hint:\n%s", out)
	}
	pressRun(m, "G")
	m.Render()
	if out := screen(m); !strings.Contains(out, "Provider p7") || !strings.Contains(out, "↑ more") {
		t.Errorf("G goes to the end:\n%s", out)
	}
	assertFits(t, m, 100, 20)
}

func TestTheWheelScrollsTheWindowAndOtherClicksDoNothing(t *testing.T) {
	var provs []fakeProv
	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("p%d", i)
		provs = append(provs, fakeProv{id: id, name: "Provider " + id, res: ok(id, "Provider "+id, win("5-hour", 10, time.Hour), win("Weekly", 5, 24*time.Hour))})
	}
	m := usageRig(t, 100, 20, provs...)
	openUsageAndSettle(m)
	m.Update(tea.MouseWheelMsg(tea.Mouse{X: 50, Y: 10, Button: tea.MouseWheelDown}))
	if m.us.scroll == 0 {
		t.Error("the wheel must scroll")
	}
	clickAt(m, 3, 3)
	if m.us == nil || m.focus == 1 {
		t.Error("a click behind the window must not reach it")
	}
}

func TestUsageGoldens(t *testing.T) {
	for _, sz := range [][2]int{{100, 30}, {60, 15}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			provs := threeProviders()
			provs = append(provs,
				fakeProv{id: "xai", name: "xAI", res: usage.Result{State: usage.CredExpired, Err: usage.ErrExpired}},
				fakeProv{id: "github-copilot", name: "GitHub Copilot", res: usage.Result{State: usage.CredReady, Report: usage.Report{ID: "github-copilot", Name: "GitHub Copilot", Note: "usage not available here", Console: "https://github.com/settings/copilot"}}})
			m := usageRig(t, sz[0], sz[1], provs...)
			openUsageAndSettle(m)
			assertFits(t, m, sz[0], sz[1])
			golden.RequireEqual(t, []byte(screen(m)))
		})
	}
	t.Run("loading-100x30", func(t *testing.T) {
		m := usageRig(t, 100, 30, threeProviders()...)
		m.openUsage() // nothing has answered
		assertFits(t, m, 100, 30)
		golden.RequireEqual(t, []byte(screen(m)))
	})
	t.Run("empty-60x15", func(t *testing.T) {
		m := usageRig(t, 60, 15, fakeProv{id: "anthropic", name: "Claude", res: usage.Result{State: usage.CredNone}})
		openUsageAndSettle(m)
		assertFits(t, m, 60, 15)
		golden.RequireEqual(t, []byte(screen(m)))
	})
}
