package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
)

// markingBackend records MarkTyped calls and the order of marks and prompts.
type markingBackend struct {
	*fakeBackend
	order []string
}

func (b *markingBackend) MarkTyped(_ context.Context, text string) error {
	b.order = append(b.order, "mark:"+text)
	return nil
}

func (b *markingBackend) Call(ctx context.Context, cmd map[string]any) (rpc.Response, error) {
	if t, _ := cmd["type"].(string); t == "prompt" || t == "steer" || t == "follow_up" {
		b.order = append(b.order, t+":"+cmd["message"].(string))
	}
	return b.fakeBackend.Call(ctx, cmd)
}

func TestATypedPromptIsMarkedBeforeItIsSent(t *testing.T) {
	be := &markingBackend{fakeBackend: &fakeBackend{}}
	m := New()
	m.Resize(120, 40)
	m.SetBackend(be, func(msg tea.Msg) { m.Update(msg) })
	m.after = func(time.Duration, func() tea.Msg) tea.Cmd { return nil }
	run(m, m.submit("fix the build", false))
	if strings.Join(be.order, "|") != "mark:fix the build|prompt:fix the build" {
		t.Fatalf("order %v", be.order)
	}
	// a steer joins a running turn: not marked
	be.order = nil
	m.working = true
	run(m, m.submit("also the tests", false))
	if len(be.order) != 1 || !strings.HasPrefix(be.order[0], "steer:") {
		t.Fatalf("steer %v", be.order)
	}
	// an extension command never becomes a turn: not marked
	be.order = nil
	m.working = false
	m.commands = append(m.commands, pi.Command{Name: "ext-cmd", Source: "extension"})
	run(m, m.submit("/ext-cmd go", false))
	if len(be.order) != 1 || be.order[0] != "prompt:/ext-cmd go" {
		t.Fatalf("extension command %v", be.order)
	}
}

func TestWithoutTheAbilityPromptsAreSentAsBefore(t *testing.T) {
	be := &fakeBackend{}
	m := newModel(be)
	run(m, m.submit("hello", false))
	if got := strings.Join(be.types(), ","); !strings.Contains(got, "prompt") {
		t.Fatalf("calls %s", got)
	}
}

func TestHealthFile(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	file := []byte(`{"generated_at":"2026-11-12T11:00:00Z","alerts":[{"level":"error","text":"pi: 2 auth errors"},{"level":"warning","text":"pi-dev: 1 tool loop"},{"level":"info","text":"costly"}]}`)
	ns := parseHealthFile("~/h.json", file, nil, now)
	if len(ns) != 2 || ns[0].Level != "error" || ns[0].Text != "health check: pi: 2 auth errors" || ns[1].Level != "warning" {
		t.Fatalf("%+v", ns)
	}
	old := []byte(`{"generated_at":"2026-11-07T11:00:00Z","alerts":[]}`)
	if ns := parseHealthFile("h.json", old, nil, now); len(ns) != 1 || !strings.Contains(ns[0].Text, "5 days old") {
		t.Fatalf("%+v", ns)
	}
	if ns := parseHealthFile("h.json", []byte("{"), nil, now); len(ns) != 1 || !strings.Contains(ns[0].Text, "not valid JSON") {
		t.Fatalf("%+v", ns)
	}
	if ns := parseHealthFile("h.json", nil, errors.New("no such file"), now); len(ns) != 1 || ns[0].Level != "warning" {
		t.Fatalf("%+v", ns)
	}
	for in, want := range map[string]string{"~/x/h.json": "/home/u/x/h.json", "rel/h.json": "/home/u/rel/h.json", "/abs/h.json": "/abs/h.json", "": ""} {
		if got := healthFilePath(in, "/home/u"); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
	// read at start into /notifications; nothing when unset
	m := newModel(&fakeBackend{})
	if m.readHealthFile() != nil {
		t.Fatal("unset must read nothing")
	}
	m.Update(healthFileMsg{notices: parseHealthFile("h", file, nil, now)})
	if len(m.ntf.list) != 2 || m.ntf.list[0].level != "error" {
		t.Fatalf("%+v", m.ntf.list)
	}
}
