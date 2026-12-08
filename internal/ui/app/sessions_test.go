package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/lock"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
)

func TestSessionPickerTabsFilterAndMarks(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "2026-10-16T00-00-00_a.jsonl")
	if err := os.WriteFile(file, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	foreignLock(t, file)
	m := newModel(&fakeBackend{})
	m.agentDir = dir
	m.sessions = []pi.Summary{{File: file, Name: "auth refactor", Cwd: "/work", Messages: 4, ID: "a"}}
	m.allSessions = append(m.sessions, pi.Summary{File: filepath.Join(dir, "b.jsonl"), Name: "other", Cwd: "/else", Messages: 1})
	m.openSessions(m.sessions, m.allSessions)
	out := ansi.Strip(screen(m))
	if !strings.Contains(out, "auth refactor") || !strings.Contains(out, "open in creampi") || !strings.Contains(out, "This folder") {
		t.Fatalf("picker:\n%s", out)
	}
	top := m.dialogs.Top()
	top.Filter = "else"
	top.SetTab(1)
	m.refreshSessions()
	got := ansi.Strip(dialog.Render(*m.dialogs.Top(), 52, &m.styles))
	if !strings.Contains(got, "other") || strings.Contains(got, "auth refactor") {
		t.Fatalf("all-tab filter:\n%s", got)
	}
}

func TestSessionPickerGolden(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.sessions = []pi.Summary{{Name: "auth refactor", Cwd: "/work", Messages: 4}}
	f := m.sessionFrame(0, "")
	golden.RequireEqual(t, []byte(ansi.Strip(dialog.Render(f, 52, &m.styles))))
}

func TestResumeFlagUsesTheSameIndex(t *testing.T) {
	dir := t.TempDir()
	body := `{"type":"session","version":3,"id":"sid","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/work"}` + "\n" +
		`{"type":"message","id":"1","parentId":null,"timestamp":"2026-10-16T00:00:01.000Z","message":{"role":"user","content":"fix it"}}` + "\n"
	file := filepath.Join(dir, "2026-10-16T00-00-00_sid.jsonl")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got := pi.Scan(dir, nil)
	if len(got) != 1 || got[0].Name != "fix it" {
		t.Fatalf("%+v", got)
	}
}

// ---- the session manager (task 2.2) ----

const mgrHdr = `{"type":"session","id":"%s","cwd":"%s","timestamp":"2026-10-1%dT09:00:00Z"%s}` + "\n"

func mgrMsg(role, text string) string {
	b, _ := json.Marshal(text)
	return `{"type":"message","message":{"role":"` + role + `","content":[{"type":"text","text":` + string(b) + `}]}}` + "\n"
}

// mgrFixture writes five sessions in two folders: a parent with a fork, a named
// one, and one that only mentions "quokka" deep inside a message.
func mgrFixture(t *testing.T) *Model {
	t.Helper()
	agent := t.TempDir()
	dir := filepath.Join(agent, "sessions", "--work--")
	other := filepath.Join(agent, "sessions", "--else--")
	for _, d := range []string{dir, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(d, name, body string, age int) string {
		p := filepath.Join(d, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC).Add(-time.Duration(age) * time.Hour)
		_ = os.Chtimes(p, mt, mt)
		return p
	}
	parent := write(dir, "2026-10-10T09-00-00_parent.jsonl",
		fmt.Sprintf(mgrHdr, "parent", "/work", 0, "")+mgrMsg("user", "build the importer")+mgrMsg("assistant", "done importing"), 5)
	write(dir, "2026-10-11T09-00-00_fork.jsonl",
		fmt.Sprintf(mgrHdr, "fork", "/work", 1, `,"parentSession":"`+parent+`"`)+mgrMsg("user", "build the importer differently")+mgrMsg("assistant", "the quokka approach works"), 2)
	write(dir, "2026-10-12T09-00-00_named.jsonl",
		fmt.Sprintf(mgrHdr, "named", "/work", 2, "")+mgrMsg("user", "random chat")+`{"type":"session_info","name":"billing fix"}`+"\n", 1)
	write(other, "2026-10-13T09-00-00_elsewhere.jsonl",
		fmt.Sprintf(mgrHdr, "else", "/else", 3, "")+mgrMsg("user", "unrelated topic")+mgrMsg("assistant", "mentions QUOKKA once"), 9)
	m := newModel(&fakeBackend{})
	m.Resize(120, 40)
	m.agentDir, m.cwd = agent, "/work"
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	_, cmd := m.Update(sessionsMsgFor(m))
	run(m, cmd)
	return m
}

func sessionsMsgFor(m *Model) sessionsMsg {
	cache := pi.Cache{}
	return sessionsMsg{
		here: pi.Scan(pi.SessionDir(pi.SessionDirOpts{AgentDir: m.agentDir, Cwd: m.cwd}), cache),
		all:  pi.ScanAll(m.agentDir, cache),
	}
}

func names(rows []sessRow) string {
	var s []string
	for _, r := range rows {
		s = append(s, r.Sum.Name)
	}
	return strings.Join(s, " | ")
}

// settleSearch feeds streamed hits until the scan ends.
func settleSearch(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for cmd != nil && time.Now().Before(deadline) {
		msg := cmd()
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				settleSearch(t, m, c)
			}
			return
		}
		_, cmd = m.Update(msg)
	}
}

func typeFilter(t *testing.T, m *Model, s string) {
	t.Helper()
	if top := m.dialogs.Top(); top != nil && !top.Searching {
		m.Update(tea.KeyPressMsg{Code: '/', Text: "/"}) // letters are keys until "/" starts the search
	}
	for _, r := range s {
		_, cmd := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		settleSearch(t, m, cmd)
	}
}

func TestManagerRecentSortAndScopes(t *testing.T) {
	m := mgrFixture(t)
	m.openSessions(sessionsMsgFor(m).here, sessionsMsgFor(m).all)
	top := m.dialogs.Top()
	if got := names(m.sessRows(0, "")); got != "billing fix | build the importer differently | build the importer" {
		t.Fatalf("this folder: %s", got)
	}
	if got := len(m.sessRows(1, "")); got != 4 {
		t.Fatalf("all: %d", got)
	}
	if !strings.Contains(top.Help, "recent") {
		t.Fatalf("help %q", top.Help)
	}
}

func TestManagerTreeSortGroupsForksUnderTheirParent(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	pressRun(m, "s") // relevance
	pressRun(m, "s") // tree
	rows := m.sessRows(0, "")
	var got []string
	for _, r := range rows {
		got = append(got, fmt.Sprintf("%d:%s", r.Depth, r.Sum.Name))
	}
	want := "0:billing fix 0:build the importer 1:build the importer differently"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v", got)
	}
	if !strings.Contains(screen(m), "└ build the importer differently") {
		t.Fatalf("no tree glyph:\n%s", screen(m))
	}
}

func TestManagerNamedOnly(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	pressRun(m, "n")
	if got := names(m.sessRows(0, "")); got != "billing fix" {
		t.Fatalf("named only: %s", got)
	}
	if !strings.Contains(m.dialogs.Top().Help, "n all") {
		t.Fatalf("help %q", m.dialogs.Top().Help)
	}
	pressRun(m, "n")
	if len(m.sessRows(0, "")) != 3 {
		t.Fatal("toggle back failed")
	}
}

func TestManagerFindsTextDeepInsideMessages(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	top := m.dialogs.Top()
	top.SetTab(1)
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyTab}) // cycles scope back; use direct tab set instead
	settleSearch(t, m, cmd)
	top.SetTab(1)
	typeFilter(t, m, "quokka")
	got := names(m.sessRows(1, "quokka"))
	if !strings.Contains(got, "build the importer differently") || !strings.Contains(got, "unrelated topic") || strings.Contains(got, "billing fix") {
		t.Fatalf("hits: %s", got)
	}
	pv := strings.Join(m.dialogs.Top().Preview, "\n")
	if !strings.Contains(pv, "› ") || !strings.Contains(strings.ToLower(pv), "quokka") {
		t.Fatalf("preview has no matching line:\n%s", pv)
	}
}

func TestManagerRegexAndBadRegex(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	m.dialogs.Top().SetTab(1)
	typeFilter(t, m, "re:quok+a")
	if !strings.Contains(names(m.sessRows(1, "re:quok+a")), "unrelated topic") {
		t.Fatalf("regex hits: %s", names(m.sessRows(1, "re:quok+a")))
	}
	m2 := mgrFixture(t)
	sm2 := sessionsMsgFor(m2)
	m2.openSessions(sm2.here, sm2.all)
	typeFilter(t, m2, "re:(")
	if !strings.Contains(strings.Join(m2.dialogs.Top().Preview, " "), "bad regex") {
		t.Fatalf("no regex error shown: %v", m2.dialogs.Top().Preview)
	}
}

func TestManagerRelevanceRanksNameMatchesFirst(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	pressRun(m, "s") // relevance
	typeFilter(t, m, "importer")
	rows := m.sessRows(0, "importer")
	if len(rows) != 2 || rows[0].Score < rows[1].Score {
		t.Fatalf("%+v", rows)
	}
}

func TestManagerPhraseAndWordsNarrow(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	typeFilter(t, m, `"importer differently"`)
	if got := names(m.sessRows(0, `"importer differently"`)); got != "build the importer differently" {
		t.Fatalf("%s", got)
	}
}

func TestManagerPreviewShowsForkParent(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	pressRun(m, "down") // second row: the fork
	pv := strings.Join(m.dialogs.Top().Preview, "\n")
	if !strings.Contains(pv, "forked from 2026-10-10T09-00-00_parent.jsonl") || !strings.Contains(pv, "/work") {
		t.Fatalf("preview:\n%s", pv)
	}
}

func TestManagerSearchStopsWhenTheDialogCloses(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	open := m.dialogs.Len() // the fixture already opened one browser: this is a second, on top
	searchText(m, "q")
	if m.sess.cancel == nil {
		t.Fatal("no search running")
	}
	pressRun(m, "esc") // leaves the search and keeps the filter
	if m.dialogs.Top() == nil || m.dialogs.Top().Filter != "q" {
		t.Fatal("the first esc should keep the filter")
	}
	pressRun(m, "esc") // clears it: the message search is over
	if m.sess.cancel != nil || m.sess.searching || m.dialogs.Top().Filter != "" {
		t.Fatal("clearing the filter should stop the search")
	}
	pressRun(m, "esc") // closes
	if m.dialogs.Len() != open-1 {
		t.Fatalf("the third esc should close the dialog: %d open, was %d", m.dialogs.Len(), open)
	}
}

func TestManagerGolden(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.now = func() time.Time { return time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC) }
	m.openSessions(sm.here, sm.all)
	pressRun(m, "s")
	pressRun(m, "s")
	golden.RequireEqual(t, []byte(ansi.Strip(dialog.Render(*m.dialogs.Top(), 70, &m.styles))))
}

func TestSearchBoxesAcceptTheVimLettersOnlyWhileSearching(t *testing.T) {
	m := mgrFixture(t)
	sm := sessionsMsgFor(m)
	m.openSessions(sm.here, sm.all)
	top := m.dialogs.Top()
	searchText(m, "kjhl")
	if top.Filter != "kjhl" || top.Tab != 0 {
		t.Fatalf("filter %q tab %d: j/k/h/l must be text while searching", top.Filter, top.Tab)
	}
	pressRun(m, "esc")
	pressRun(m, "l") // idle again: l switches tab
	if top.Tab != 1 || top.Filter != "kjhl" {
		t.Fatalf("idle: tab %d filter %q: l must switch tab and leave the kept filter", top.Tab, top.Filter)
	}
	// and where there is no search field they move too
	m2 := dlgModel(t, false, "a", "b")
	openDlg(t, m2, "")
	pressRun(m2, "j")
	if m2.dialogs.Top().Cursor != 1 {
		t.Fatalf("j did not move in a dialog without a filter: %d", m2.dialogs.Top().Cursor)
	}
	pressRun(m2, "k")
	if m2.dialogs.Top().Cursor != 0 {
		t.Fatal("k did not move back")
	}
}

func TestPaletteFilterCanTypeL(t *testing.T) {
	m := newModel(&fakeBackend{})
	m.openPalette()
	searchText(m, "model")
	top := m.dialogs.Top()
	if top.Filter != "model" || top.Tab != 0 {
		t.Fatalf("filter %q tab %d", top.Filter, top.Tab)
	}
}

// ---- delete from the manager (task 2.3) ----

type trashLog struct{ moved []string }

func (l *trashLog) fn(_ context.Context, f string) (bool, error) {
	l.moved = append(l.moved, f)
	return true, os.Remove(f)
}

// delRig opens the manager on the fixture, with a fake trash tool, and moves
// the cursor to the session named name (tree/recent order does not matter).
func delRig(t *testing.T, name string) (*Model, *trashLog, pi.Summary) {
	t.Helper()
	m := mgrFixture(t) // opens the manager
	log := &trashLog{}
	m.trash = log.fn
	top := m.dialogs.Top()
	for i, r := range m.sessRows(0, "") {
		if r.Sum.Name == name {
			top.Cursor = i
			return m, log, r.Sum
		}
	}
	t.Fatalf("no session %q", name)
	return nil, nil, pi.Summary{}
}

func TestDeleteAsksThenMovesToTrashAndTheRowDisappears(t *testing.T) {
	m, log, s := delRig(t, "billing fix")
	pressRun(m, "d")
	if m.picker != "sessdel" || !strings.Contains(screen(m), "Delete session?") {
		t.Fatalf("no confirm:\n%s", screen(m))
	}
	pressRun(m, "down")
	pressRun(m, "enter")
	if len(log.moved) != 1 || log.moved[0] != s.File {
		t.Fatalf("moved %v", log.moved)
	}
	if m.picker != "sessions" || strings.Contains(names(m.sessRows(0, "")), "billing fix") {
		t.Fatalf("picker %q rows %s", m.picker, names(m.sessRows(0, "")))
	}
	if !strings.Contains(m.toast, "moved to trash") {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestDeleteCancelAndEscKeepTheSession(t *testing.T) {
	m, log, s := delRig(t, "billing fix")
	pressRun(m, "d")
	pressRun(m, "enter") // cursor on Cancel
	if len(log.moved) != 0 || m.picker != "sessions" {
		t.Fatalf("moved %v picker %q", log.moved, m.picker)
	}
	pressRun(m, "d")
	pressRun(m, "esc")
	if len(log.moved) != 0 || m.picker != "sessions" || m.dialogs.Len() != 1 {
		t.Fatalf("moved %v picker %q dialogs %d", log.moved, m.picker, m.dialogs.Len())
	}
	if _, err := os.Stat(s.File); err != nil {
		t.Fatal("file gone")
	}
}

func TestDeleteIsRefusedBeforeAskingForAClaimedSession(t *testing.T) {
	m, log, s := delRig(t, "billing fix")
	claim := filepath.Join(pi.ClaimsDir(m.agentDir), "1-a.json")
	_ = os.MkdirAll(filepath.Dir(claim), 0o755)
	b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionFile": s.File, "sessionId": s.ID})
	_ = os.WriteFile(claim, b, 0o600)
	pressRun(m, "d")
	if m.picker != "sessions" || !strings.Contains(m.toast, "open in pi") || len(log.moved) != 0 {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
}

func TestDeleteIsRefusedForTheOpenSession(t *testing.T) {
	m, log, s := delRig(t, "billing fix")
	m.be = &fakeBackend{file: s.File}
	pressRun(m, "d")
	if !strings.Contains(m.toast, "open session") || len(log.moved) != 0 {
		t.Fatalf("toast %q", m.toast)
	}
}

func TestAClaimThatAppearsWhileTheQuestionIsOpenStillStopsTheDelete(t *testing.T) {
	m, log, s := delRig(t, "billing fix")
	pressRun(m, "d") // passes the first check
	claim := filepath.Join(pi.ClaimsDir(m.agentDir), "1-a.json")
	_ = os.MkdirAll(filepath.Dir(claim), 0o755)
	b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionFile": s.File, "sessionId": s.ID})
	_ = os.WriteFile(claim, b, 0o600)
	pressRun(m, "down")
	pressRun(m, "enter")
	if len(log.moved) != 0 || !strings.Contains(m.toast, "open in pi") {
		t.Fatalf("moved %v toast %q", log.moved, m.toast)
	}
	if _, err := os.Stat(s.File); err != nil {
		t.Fatal("deleted a session that was claimed in the meantime")
	}
}

func TestNoTrashToolAsksForPermanentDelete(t *testing.T) {
	m, _, s := delRig(t, "billing fix")
	m.trash = func(context.Context, string) (bool, error) { return false, nil }
	pressRun(m, "d")
	pressRun(m, "down")
	pressRun(m, "enter")
	if m.picker != "sessdelperm" || !strings.Contains(screen(m), "No trash tool found") {
		t.Fatalf("picker %q:\n%s", m.picker, screen(m))
	}
	if _, err := os.Stat(s.File); err != nil {
		t.Fatal("deleted before the user agreed")
	}
	pressRun(m, "down")
	pressRun(m, "enter")
	if _, err := os.Stat(s.File); err == nil {
		t.Fatal("not deleted after agreeing")
	}
	if m.picker != "sessions" || !strings.Contains(m.toast, "deleted") {
		t.Fatalf("picker %q toast %q", m.picker, m.toast)
	}
}

func TestDeleteGolden(t *testing.T) {
	m, _, _ := delRig(t, "billing fix")
	pressRun(m, "d")
	golden.RequireEqual(t, []byte(ansi.Strip(dialog.Render(*m.dialogs.Top(), 60, &m.styles))))
}

// ---- rename from the manager (task 2.4) ----

func renameRig(t *testing.T, name string, be *fakeBackend) (*Model, pi.Summary) {
	t.Helper()
	m, _, s := delRig(t, name)
	m.be = be
	return m, s
}

func TestRenameAnotherSessionGoesThroughTheBridgeAndTheListUpdates(t *testing.T) {
	be := &fakeBackend{renameOther: true}
	m, s := renameRig(t, "billing fix", be)
	pressRun(m, "r")
	if m.followUp != "renamefile" || !strings.Contains(screen(m), "Rename session") {
		t.Fatalf("no prompt:\n%s", screen(m))
	}
	top := m.dialogs.Top()
	if top.Text != "billing fix" {
		t.Fatalf("prompt not prefilled with the current name: %q", top.Text)
	}
	top.Text = ""
	typeText(m, "invoices")
	pressRun(m, "enter")
	if len(be.fileRenames) != 1 || be.fileRenames[0] != s.File+"=invoices" {
		t.Fatalf("renames %v", be.fileRenames)
	}
	if m.picker != "sessions" || !strings.Contains(names(m.sessRows(0, "")), "invoices") {
		t.Fatalf("picker %q rows %s", m.picker, names(m.sessRows(0, "")))
	}
}

func TestRenameEscCancels(t *testing.T) {
	be := &fakeBackend{renameOther: true}
	m, _ := renameRig(t, "billing fix", be)
	pressRun(m, "r")
	pressRun(m, "esc")
	if len(be.fileRenames) != 0 || m.picker != "sessions" || m.followUp != "" || m.dialogs.Len() != 1 {
		t.Fatalf("renames %v picker %q follow %q dialogs %d", be.fileRenames, m.picker, m.followUp, m.dialogs.Len())
	}
}

func TestRenameNeedsTheBridge(t *testing.T) {
	be := &fakeBackend{renameOther: false}
	m, _ := renameRig(t, "billing fix", be)
	pressRun(m, "r")
	if m.followUp != "" || !strings.Contains(m.toast, "needs the creampi extension") {
		t.Fatalf("follow %q toast %q", m.followUp, m.toast)
	}
}

func TestRenameIsRefusedForAClaimedSession(t *testing.T) {
	be := &fakeBackend{renameOther: true}
	m, s := renameRig(t, "billing fix", be)
	claim := filepath.Join(pi.ClaimsDir(m.agentDir), "1-a.json")
	_ = os.MkdirAll(filepath.Dir(claim), 0o755)
	b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionFile": s.File, "sessionId": s.ID})
	_ = os.WriteFile(claim, b, 0o600)
	pressRun(m, "r")
	if m.followUp != "" || !strings.Contains(m.toast, "open in pi") || len(be.fileRenames) != 0 {
		t.Fatalf("follow %q toast %q", m.followUp, m.toast)
	}
}

func TestAClaimThatAppearsWhilePromptIsOpenStopsTheRename(t *testing.T) {
	be := &fakeBackend{renameOther: true}
	m, s := renameRig(t, "billing fix", be)
	pressRun(m, "r")
	claim := filepath.Join(pi.ClaimsDir(m.agentDir), "1-a.json")
	_ = os.MkdirAll(filepath.Dir(claim), 0o755)
	b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionFile": s.File, "sessionId": s.ID})
	_ = os.WriteFile(claim, b, 0o600)
	typeText(m, "x")
	pressRun(m, "enter")
	if len(be.fileRenames) != 0 || !strings.Contains(m.toast, "open in pi") {
		t.Fatalf("renames %v toast %q", be.fileRenames, m.toast)
	}
}

func TestRenameOfTheOpenSessionUsesRPCNotTheBridge(t *testing.T) {
	be := &fakeBackend{renameOther: true}
	m, s := renameRig(t, "billing fix", be)
	be.file = s.File // this one is open
	pressRun(m, "r")
	m.dialogs.Top().Text = ""
	typeText(m, "live name")
	pressRun(m, "enter")
	if len(be.fileRenames) != 0 {
		t.Fatalf("the open session went through the bridge: %v", be.fileRenames)
	}
	if !be.renamedTo("live name") || m.sessionName != "live name" {
		t.Fatalf("rpc rename missing; session name %q", m.sessionName)
	}
}

func TestEmptyNameIsRejected(t *testing.T) {
	be := &fakeBackend{renameOther: true}
	m, _ := renameRig(t, "billing fix", be)
	pressRun(m, "r")
	m.dialogs.Top().Text = "   "
	pressRun(m, "enter")
	if len(be.fileRenames) != 0 || !strings.Contains(m.toast, "name is needed") {
		t.Fatalf("renames %v toast %q", be.fileRenames, m.toast)
	}
}

func TestSpacesCanBeTypedInDialogFields(t *testing.T) {
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	// a search box: several words, but never a leading space
	m := mgrFixture(t)
	top := m.dialogs.Top()
	m.Update(space)
	if top.Filter != "" || top.Searching {
		t.Fatalf("a space with the search idle does nothing: %q searching %v", top.Filter, top.Searching)
	}
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m.Update(space)
	if top.Filter != "" {
		t.Fatalf("a search must not start with a space: %q", top.Filter)
	}
	typeText(m, "x")
	m.Update(space)
	typeText(m, "y")
	if top.Filter != "x y" {
		t.Fatalf("filter %q", top.Filter)
	}
	// an input field: names with spaces
	be := &fakeBackend{renameOther: true}
	m2, _ := renameRig(t, "billing fix", be)
	pressRun(m2, "r")
	in := m2.dialogs.Top()
	in.Text = ""
	typeText(m2, "a")
	m2.Update(space)
	typeText(m2, "b")
	if in.Text != "a b" {
		t.Fatalf("input %q", in.Text)
	}
}

// ---- the browser opens at once and fills as files are read ---

// bigProfile writes n small sessions under agent/sessions/<n folders>/ and
// returns the agent dir.
func bigProfile(t *testing.T, n int) string {
	t.Helper()
	agent := t.TempDir()
	for i := 0; i < n; i++ {
		dir := filepath.Join(agent, "sessions", fmt.Sprintf("--work-%d--", i%40))
		_ = os.MkdirAll(dir, 0o755)
		body := fmt.Sprintf(`{"type":"session","version":3,"id":"s%d","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/work/%d"}`, i, i%40) + "\n" +
			fmt.Sprintf(`{"type":"message","id":"a","parentId":null,"timestamp":"2026-10-16T00:00:01.000Z","message":{"role":"user","content":[{"type":"text","text":"question number %d"}]}}`, i) + "\n"
		name := fmt.Sprintf("2026-10-16T00-%02d-%02d-000Z_s%d.jsonl", i/60%60, i%60, i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return agent
}

func TestBrowserOpensAtOnceWithAReadingRowAndFillsAsFilesAreRead(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir()) // a cold index
	agent := bigProfile(t, 3000)
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.agentDir, m.cwd = agent, "/work/0"

	start := time.Now()
	msg := m.loadSessions()()
	if _, cmd := m.Update(msg); cmd == nil {
		t.Fatal("a scan was expected to continue")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("opening took %v: it must not wait for the files", took)
	}
	if m.picker != "sessions" || m.dialogs.Top() == nil {
		t.Fatal("the browser should be open already")
	}
	out := screen(m)
	if !strings.Contains(out, "reading sessions… 0/3000") {
		t.Fatalf("the reading row is missing:\n%s", out)
	}

	// pump the scan: each batch redraws the list; at the end the row goes
	sc := m.sessScan
	sawPartial := false
	for steps := 0; m.sessScan != nil && steps < 10000; steps++ {
		_, _ = m.Update(m.readMore(sc)().(sessBatchMsg))
		if m.sessScan != nil && sc.done > 0 && sc.done < 3000 {
			sawPartial = true
		}
	}
	if m.sessScan != nil {
		t.Fatalf("the scan never finished (%d/%d)", m.sessScan.done, m.sessScan.total)
	}
	if !sawPartial {
		t.Error("the list should have been shown part-way")
	}
	if len(m.allSessions) != 3000 {
		t.Fatalf("%d sessions listed", len(m.allSessions))
	}
	if strings.Contains(screen(m), "reading sessions") {
		t.Fatal("the reading row should be gone")
	}
}

func TestAnOlderScanIsFinishedButNotMergedAfterANewerListing(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	agent := bigProfile(t, 50)
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.agentDir, m.cwd = agent, "/work/0"
	m.Update(m.loadSessions()())
	old := m.sessScan
	m.Update(m.loadSessions()()) // the user opened the browser again
	if m.sessScan == old || m.sessScan == nil {
		t.Fatal("setup: a newer scan should have replaced the old one")
	}
	_, _ = m.Update(sessBatchMsg{sc: old, sums: []pi.Summary{{File: "/old/x.jsonl", Name: "from the old scan"}}, last: true})
	if len(m.allSessions) != 0 || m.sessScan == nil || m.sessScan.done != 0 {
		t.Fatalf("the old scan changed the list: %d sessions, scan %+v", len(m.allSessions), m.sessScan)
	}
}

func TestOpeningAgainWithEverythingCachedShowsNoReadingRow(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	agent := bigProfile(t, 30)
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.agentDir, m.cwd = agent, "/work/0"
	m.Update(m.loadSessions()())
	for sc := m.sessScan; m.sessScan != nil; {
		_, cmd := m.Update(m.readMore(sc)().(sessBatchMsg))
		if m.sessScan == nil {
			run(m, cmd) // the last batch asks for the index to be saved
		}
	}
	for i := 0; i < 200; i++ { // the index is saved in the background
		if _, err := os.Stat(pi.IndexPath()); err == nil {
			break
		}
		<-time.After(10 * time.Millisecond)
	}
	m.closeDialog()
	m.Update(m.loadSessions()())
	if m.sessScan != nil || strings.Contains(screen(m), "reading sessions") || len(m.allSessions) != 30 {
		t.Fatalf("scan %v, %d sessions\n%s", m.sessScan, len(m.allSessions), screen(m))
	}
}

// foreignLock writes a session lock owned by a running process that is not this
// one (a stand-in for another creampi) and returns its pid.
func foreignLock(t *testing.T, file string) int {
	t.Helper()
	cmd := exec.Command("sleep", "120")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	host, _ := os.Hostname()
	b, _ := json.Marshal(lock.Info{PID: cmd.Process.Pid, Host: host, StartTicks: lock.StartTicks(cmd.Process.Pid), Version: "test"})
	if err := os.WriteFile(lock.Path(file), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// ---- who has a session open ----------------------------

func ownerModel(t *testing.T) (*Model, *fakeBackend, string, string) {
	t.Helper()
	dir := t.TempDir()
	mine := filepath.Join(dir, "2026-10-16T00-00-02_mine.jsonl")
	other := filepath.Join(dir, "2026-10-16T00-00-03_other.jsonl")
	for _, f := range []string{mine, other} {
		if err := os.WriteFile(f, []byte("{}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fb := &fakeBackend{file: mine}
	m := newModel(fb)
	m.Resize(140, 40)
	m.agentDir = dir
	m.sessions = []pi.Summary{
		{File: other, Name: "newer, not mine", Cwd: "/work", Messages: 3, ID: "o", Mod: time.Now()},
		{File: mine, Name: "the one I am in", Cwd: "/work", Messages: 5, ID: "m", Mod: time.Now().Add(-time.Hour)},
	}
	m.allSessions = m.sessions
	m.openSessions(m.sessions, m.allSessions)
	return m, fb, mine, other
}

func TestOwnSessionIsMarkedCurrentListedFirstAndNeverCalledLocked(t *testing.T) {
	m, _, mine, _ := ownerModel(t)
	// our own lock, as a running creampi really holds it
	l, err := lock.Acquire(mine, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Release)
	m.fillSessions()
	out := ansi.Strip(screen(m))
	iMine, iOther := strings.Index(out, "the one I am in"), strings.Index(out, "newer, not mine")
	if iMine < 0 || iOther < 0 || iMine > iOther {
		t.Fatalf("the current session should come first:\n%s", out)
	}
	if !strings.Contains(out, "● current") || strings.Contains(out, "locked") || strings.Contains(out, "open in") {
		t.Fatalf("\n%s", out)
	}
}

func TestEnterOnTheCurrentSessionJustClosesTheBrowser(t *testing.T) {
	m, fb, _, _ := ownerModel(t)
	run(m, m.resumeSelected())
	if len(fb.switches) != 0 {
		t.Fatalf("switched to %v: that would reopen the session you are in", fb.switches)
	}
	if m.dialogs.Top() != nil {
		t.Fatal("the browser should be closed")
	}
}

func TestADeadOwnersLockIsNotShown(t *testing.T) {
	m, _, _, other := ownerModel(t)
	host, _ := os.Hostname()
	b, _ := json.Marshal(lock.Info{PID: 2147483000, Host: host, Version: "test"}) // no such process
	if err := os.WriteFile(lock.Path(other), b, 0o600); err != nil {
		t.Fatal(err)
	}
	m.fillSessions()
	if out := ansi.Strip(screen(m)); strings.Contains(out, "open in") || strings.Contains(out, "locked") {
		t.Fatalf("a leftover lock must not mark a session:\n%s", out)
	}
}

func TestSessionOpenInAnotherCreampiIsSaidInWordsInTheRowAndThePane(t *testing.T) {
	m, _, _, other := ownerModel(t)
	pid := foreignLock(t, other)
	m.fillSessions()
	top := m.dialogs.Top()
	top.Cursor = 0 // the other session is first after the current one: move to it
	for i, r := range m.sessRows(0, "") {
		if r.Sum.File == other {
			top.Cursor = i
		}
	}
	m.fillSessions()
	out := ansi.Strip(screen(m))
	want := fmt.Sprintf("open in creampi %d", pid)
	if !strings.Contains(out, want) || !strings.Contains(out, fmt.Sprintf("Open in another creampi (process %d)", pid)) {
		t.Fatalf("missing %q:\n%s", want, out)
	}
}

// ---- fork instead of fail ------------------------------

func cursorOn(t *testing.T, m *Model, file string) {
	t.Helper()
	for i, r := range m.sessRows(0, "") {
		if r.Sum.File == file {
			m.dialogs.Top().Cursor = i
			m.fillSessions()
			return
		}
	}
	t.Fatalf("%s is not listed", file)
}

func TestEnterOnASessionOpenElsewhereAsksAndCancelWritesAndSwitchesNothing(t *testing.T) {
	m, fb, _, other := ownerModel(t)
	foreignLock(t, other)
	before, _ := os.ReadFile(other)
	cursorOn(t, m, other)
	run(m, m.resumeSelected())
	if m.picker != "sessfork" || !strings.Contains(ansi.Strip(screen(m)), "Fork a copy") {
		t.Fatalf("picker %q:\n%s", m.picker, ansi.Strip(screen(m)))
	}
	if len(fb.switches) != 0 || len(fb.forkSrcs) != 0 {
		t.Fatal("nothing may happen before the user chooses")
	}
	pressRun(m, "enter") // the first item is Cancel
	if m.picker != "sessions" || len(fb.forkSrcs) != 0 || len(fb.switches) != 0 {
		t.Fatalf("cancel: picker %q forks %v switches %v", m.picker, fb.forkSrcs, fb.switches)
	}
	after, _ := os.ReadFile(other)
	if string(before) != string(after) {
		t.Fatal("the held session was changed")
	}
}

func TestForkChoiceRestartsOnACopyAndNeverSwitchesToTheHeldFile(t *testing.T) {
	m, fb, _, other := ownerModel(t)
	foreignLock(t, other)
	cursorOn(t, m, other)
	run(m, m.resumeSelected())
	m.dialogs.Top().Cursor = 1
	cmd := m.confirmFork()
	msg := cmd()
	if len(fb.forkSrcs) != 1 || fb.forkSrcs[0] != other || len(fb.switches) != 0 {
		t.Fatalf("forks %v switches %v", fb.forkSrcs, fb.switches)
	}
	if am, ok := msg.(sessionActMsg); !ok || am.what != "fork a copy" || am.err != nil {
		t.Fatalf("%#v", msg)
	}
	if m.dialogs.Top() != nil {
		t.Fatal("the browser should close")
	}
}

func TestAFailedForkIsReportedAndLeavesCreampiRunning(t *testing.T) {
	m, fb, _, other := ownerModel(t)
	fb.forkErr = errors.New("the source vanished")
	foreignLock(t, other)
	cursorOn(t, m, other)
	run(m, m.resumeSelected())
	m.dialogs.Top().Cursor = 1
	msg := m.confirmFork()()
	m.working, m.saving = true, true
	_, cmd := m.Update(msg)
	run(m, cmd)
	if m.saving || m.working || !strings.Contains(m.toast, "the source vanished") {
		t.Fatalf("saving %v working %v toast %q", m.saving, m.working, m.toast)
	}
}

func TestEscFromTheForkPromptReturnsToTheBrowser(t *testing.T) {
	m, _, _, other := ownerModel(t)
	foreignLock(t, other)
	cursorOn(t, m, other)
	run(m, m.resumeSelected())
	pressRun(m, "esc")
	if m.picker != "sessions" || m.dialogs.Top() == nil {
		t.Fatalf("picker %q", m.picker)
	}
}

// ---- the large browser ---------------------------------

func largeBrowser(t *testing.T, n int) (*Model, string) {
	t.Helper()
	m, newest, cmd := largeBrowserCmd(t, n)
	run(m, cmd)
	return m, newest
}

func largeBrowserCmd(t *testing.T, n int) (*Model, string, tea.Cmd) {
	t.Helper()
	dir := t.TempDir()
	var sums []pi.Summary
	var newest string
	for i := 0; i < n; i++ {
		f := filepath.Join(dir, fmt.Sprintf("2026-10-16T00-00-%02d_s%d.jsonl", i, i))
		body := fmt.Sprintf(`{"type":"session","version":3,"id":"s%d","timestamp":"2026-10-16T00:00:00.000Z","cwd":"/work"}`, i) + "\n" +
			fmt.Sprintf(`{"type":"message","id":"a","message":{"role":"user","content":[{"type":"text","text":"first question %d"}]}}`, i) + "\n" +
			fmt.Sprintf(`{"type":"message","id":"b","message":{"role":"assistant","content":[{"type":"text","text":"answer"}]}}`) + "\n" +
			fmt.Sprintf(`{"type":"message","id":"c","message":{"role":"user","content":[{"type":"text","text":"LATEST-MARKER-%d"}]}}`, i) + "\n"
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		sums = append(sums, pi.Summary{File: f, ID: fmt.Sprintf("s%d", i), Name: fmt.Sprintf("session number %02d", i), First: fmt.Sprintf("first question %d", i), Cwd: "/work", Messages: 3, Mod: time.Date(2026, 10, 16, 0, 0, i, 0, time.UTC)})
		newest = f
	}
	m := newModel(&fakeBackend{})
	m.Resize(140, 40)
	m.agentDir = dir
	m.now = func() time.Time { return time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC) }
	m.sessions, m.allSessions = sums, sums
	return m, newest, m.openSessions(sums, sums)
}

func TestLargeBrowserListsMoreThanEightRowsAndSaysHowToRenameAndDelete(t *testing.T) {
	m, _ := largeBrowser(t, 30)
	out := ansi.Strip(screen(m))
	rows := 0
	for i := 0; i < 30; i++ {
		if strings.Contains(out, fmt.Sprintf("session number %02d", i)) {
			rows++
		}
	}
	if rows <= 8 {
		t.Fatalf("only %d rows visible at 140x40:\n%s", rows, out)
	}
	if !strings.Contains(out, "r rename") || !strings.Contains(out, "d delete") {
		t.Fatalf("the help should list the rename and delete keys:\n%s", out)
	}
}

func TestLatestUserMessageAppearsInThePaneAfterItIsReadFromTheFile(t *testing.T) {
	m, newest := largeBrowser(t, 5)
	// the newest session is on top: its latest message is requested when it is highlighted
	if strings.Contains(ansi.Strip(screen(m)), "LATEST-MARKER-4") {
		t.Log("already read")
	}
	_, _ = m.Update(sessLastMsg{file: newest, text: pi.LastUserMessage(newest)})
	out := ansi.Strip(screen(m))
	if !strings.Contains(out, "latest: LATEST-MARKER-4") || !strings.Contains(out, "first question 4") {
		t.Fatalf("pane lacks first/latest:\n%s", out)
	}
}

func TestLatestMessageIsReadOncePerSessionAndOnlyForTheHighlightedOne(t *testing.T) {
	m, newest, cmd := largeBrowserCmd(t, 5)
	if cmd == nil {
		t.Fatal("opening should return the read")
	}
	if !m.sess.lastBusy[newest] {
		t.Fatalf("opening the browser should have started reading the highlighted session: %v", m.sess.lastBusy)
	}
	if len(m.sess.lastBusy) != 1 {
		t.Fatalf("only the highlighted session is read: %v", m.sess.lastBusy)
	}
	if cmd := m.wantLast(); cmd != nil {
		t.Fatal("a read already in flight must not be started twice")
	}
	m.Update(sessLastMsg{file: newest, text: "x"})
	if m.sess.lastBusy[newest] || m.wantLast() != nil {
		t.Fatal("a known message is not read again")
	}
}

func TestLargeBrowserGolden(t *testing.T) {
	m, newest := largeBrowser(t, 14)
	m.Update(sessLastMsg{file: newest, text: "LATEST-MARKER-13"})
	golden.RequireEqual(t, []byte(maskPathLines(ansi.Strip(screen(m)))))
}
