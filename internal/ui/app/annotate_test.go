package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/langfuse"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
)

// lfServer is a Langfuse server as its documentation describes it (see internal/langfuse's tests): scores saved by id, comments,
// queues, configs, one project, the observations list.
type lfServer struct {
	mu       sync.Mutex
	scores   map[string]map[string]any
	comments []map[string]any
	items    []map[string]any
	roots    []map[string]any
	reqs     []string
	down     bool // writes answer 503
	noConfig bool
}

func newLF(t *testing.T) (*lfServer, langfuse.Settings) {
	f := &lfServer{scores: map[string]map[string]any{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, langfuse.Settings{PublicKey: "pk-lf-app-test-1", SecretKey: "sk-lf-app-test-2", BaseURL: srv.URL}
}

func (f *lfServer) writes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if strings.HasPrefix(r, "POST") {
			n++
		}
	}
	return n
}

func (f *lfServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	body, _ := io.ReadAll(r.Body)
	var in map[string]any
	_ = json.Unmarshal(body, &in)
	out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if r.Method == "POST" && f.down {
		w.WriteHeader(503)
		fmt.Fprint(w, `{"message":"the server is busy"}`)
		return
	}
	switch {
	case r.URL.Path == "/api/public/projects":
		out(map[string]any{"data": []map[string]any{{"id": "proj1"}}})
	case r.URL.Path == "/api/public/v2/observations":
		out(map[string]any{"data": f.roots})
	case r.URL.Path == "/api/public/score-configs":
		if f.noConfig {
			out(map[string]any{"data": []any{}, "meta": map[string]any{"totalPages": 1}})
			return
		}
		out(map[string]any{"data": []map[string]any{
			{"id": "c1", "name": "quality", "dataType": "NUMERIC", "minValue": 1, "maxValue": 5},
			{"id": "c2", "name": "pass_fail", "dataType": "CATEGORICAL", "categories": []map[string]any{{"label": "pass"}, {"label": "fail"}}},
		}, "meta": map[string]any{"totalPages": 1}})
	case r.URL.Path == "/api/public/v3/scores":
		var data []map[string]any
		for _, s := range f.scores {
			data = append(data, s)
		}
		out(map[string]any{"data": data})
	case r.URL.Path == "/api/public/scores":
		id, _ := in["id"].(string)
		s := map[string]any{"id": id, "traceId": in["traceId"], "name": in["name"], "dataType": in["dataType"], "source": "API", "comment": in["comment"], "createdAt": time.Now().UTC().Format(time.RFC3339Nano)}
		if v, ok := in["value"].(float64); ok {
			s["value"] = v
		} else {
			s["stringValue"] = in["value"]
		}
		f.scores[id] = s
		out(map[string]any{"id": id})
	case r.URL.Path == "/api/public/comments":
		f.comments = append(f.comments, in)
		out(map[string]any{"id": "cm"})
	case r.URL.Path == "/api/public/annotation-queues":
		out(map[string]any{"data": []map[string]any{{"id": "q1", "name": "first"}, {"id": "q2", "name": "second"}}})
	case strings.HasPrefix(r.URL.Path, "/api/public/annotation-queues/"):
		in["queue"] = strings.Split(r.URL.Path, "/")[4]
		f.items = append(f.items, in)
		out(map[string]any{"id": "i"})
	default:
		w.WriteHeader(404)
	}
}

func lfRoot(trace string, turn int, at time.Time) map[string]any {
	return map[string]any{"traceId": trace, "name": "Agent Input", "startTime": at.UTC().Format(time.RFC3339Nano), "metadata": map[string]any{"turn_number": turn}}
}

var t0 = time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)

// annotateModel is a conversation of three turns (each closed by a reply rule) in a session with an id, and a Langfuse settings hook.
func annotateModel(t *testing.T, s langfuse.Settings) *Model {
	t.Helper()
	m := newModel(&fakeBackend{file: filepath.Join(t.TempDir(), "2026-11-12T10-00-00-000Z_sess-123.jsonl")})
	m.configFile = filepath.Join(t.TempDir(), "config.json")
	m.lfSettings = func() (langfuse.Settings, error) { return s, nil }
	prompts := []string{"why is the build slow?", "fix it", "thanks"}
	for i, p := range prompts {
		m.list.Append(chat.NewUser(fmt.Sprintf("u%d", i+1), p).WithTime(t0.Add(time.Duration(i) * 10 * time.Minute)))
		a := chat.NewAssistantText(fmt.Sprintf("a%d", i+1), m.md)
		a.Finish(fmt.Sprintf("answer %d", i+1))
		m.list.Append(a)
		m.list.Append(chat.NewReplyRule(fmt.Sprintf("r%d", i+1), "fake-1", "fake", time.Second))
	}
	m.Render()
	pressRun(m, "tab")
	return m
}

func annotateText(m *Model) string {
	var rows []string
	for _, it := range m.dialogs.Top().Items {
		rows = append(rows, it.Label+" "+it.Hint)
	}
	if f := m.dialogs.Top().Foot; f != "" {
		rows = append(rows, "FOOT "+f)
	}
	return strings.Join(rows, "\n")
}

// goTurn puts the cursor in the answer of turn n and presses ga.
func goTurn(m *Model, n int) {
	m.list.SetCursor(chat.Cell{Idx: m.list.IndexOf(fmt.Sprintf("a%d", n)), Line: 0, Col: 0})
	pressRun(m, "g")
	pressRun(m, "a")
}

func selectRow(t *testing.T, m *Model, label string) {
	t.Helper()
	top := m.dialogs.Top()
	i := 0
	for _, it := range top.Items {
		if it.Header {
			continue
		}
		if it.Label == label {
			top.Cursor = i
			return
		}
		i++
	}
	t.Fatalf("no row %q in:\n%s", label, annotateText(m))
}

func typeLF(m *Model, s string) {
	for _, r := range s {
		if r == ' ' {
			pressRun(m, "space")
			continue
		}
		pressRun(m, string(r))
	}
}

func TestGAOpensTheTraceOfTheTurnTheCursorIsInWithItsIdTimeAndPrompt(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-aaaa1111", 1, t0), lfRoot("trace-bbbb2222", 2, t0.Add(10*time.Minute)), lfRoot("trace-cccc3333", 3, t0.Add(20*time.Minute))}
	m := annotateModel(t, s)
	goTurn(m, 3)
	if m.picker != "annotate" || m.mode().Name != "ANNOTATE" {
		t.Fatalf("picker %q mode %q", m.picker, m.mode().Name)
	}
	text := annotateText(m)
	for _, want := range []string{"Turn 3: thanks", "Trace trace-cc", "matched by the turn number", "quality number 1–5", "pass_fail pass / fail", "Comment on the trace", "Add to an annotation queue", "Open in the browser"} {
		if !strings.Contains(text, want) {
			t.Errorf("the window lacks %q:\n%s", want, text)
		}
	}
	// the session id is the one in the file's name
	found := false
	for _, r := range f.reqs {
		found = found || strings.Contains(r, "/v2/observations")
	}
	if !found {
		t.Error("the observations list was not asked")
	}
}

func TestSlashAnnotateIsTheLastTurnAndNothingIsSentWithoutKeys(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-cccc3333", 3, t0.Add(20*time.Minute))}
	m := annotateModel(t, s)
	m.palette = false
	run(m, m.annotateTurn(m.list.LastTurn()))
	if !strings.Contains(annotateText(m), "Turn 3: thanks") {
		t.Errorf("the last turn:\n%s", annotateText(m))
	}
	// not set up: said plainly, no request
	n := len(f.reqs)
	m2 := annotateModel(t, s)
	m2.lfSettings = func() (langfuse.Settings, error) { return langfuse.Settings{}, langfuse.NotSetUp }
	goTurn(m2, 1)
	if m2.dialogs.Len() != 0 || !strings.Contains(m2.toast, "tracing is not set up") || !strings.Contains(m2.toast, "LANGFUSE_PUBLIC_KEY") {
		t.Errorf("toast %q dialogs %d", m2.toast, m2.dialogs.Len())
	}
	if len(f.reqs) != n {
		t.Error("a request was made without settings")
	}
}

func TestOpeningAndReadingATracedSessionMakesNoRequest(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-aaaa1111", 1, t0)}
	m := annotateModel(t, s)
	for _, k := range []string{"k", "k", "J", "g", "g", "]", "enter", "esc"} {
		pressRun(m, k)
	}
	m.Render()
	if len(f.reqs) != 0 {
		t.Errorf("requests without being asked: %v", f.reqs)
	}
}

func TestATurnWhoseTraceHasNotArrivedYetSaysSoAndOffersToLookAgain(t *testing.T) {
	f, s := newLF(t)
	m := annotateModel(t, s)
	goTurn(m, 2)
	text := annotateText(m)
	if !strings.Contains(text, "no trace was found for this turn") || !strings.Contains(text, "Look again") {
		t.Fatalf("%s", text)
	}
	before := f.writes()
	f.roots = []map[string]any{lfRoot("trace-bbbb2222", 2, t0.Add(10*time.Minute))}
	pressRun(m, "enter") // Look again
	if !strings.Contains(annotateText(m), "Trace trace-bb") {
		t.Errorf("looked again and found it:\n%s", annotateText(m))
	}
	if f.writes() != before {
		t.Error("nothing is saved by looking")
	}
}

func TestATraceChosenByTimeSaysSo(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-branch99", 7, t0.Add(10*time.Minute+3*time.Second))}
	m := annotateModel(t, s)
	goTurn(m, 2)
	if text := annotateText(m); !strings.Contains(text, "Trace trace-br") || !strings.Contains(text, "matched by time") {
		t.Errorf("%s", text)
	}
}

func TestACategoryWithACommentIsSavedAndChangingYourMindLeavesOneScoreOfYoursAndAnotherPersonsAlone(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-bbbb2222", 2, t0.Add(10*time.Minute))}
	m := annotateModel(t, s)
	_ = config.Update(m.cfgPath(), func(c *config.File) { c.Trace.Annotator = "ana-3f9a" })
	// a colleague has scored the turn already
	f.scores["colleague"] = map[string]any{"id": "colleague", "traceId": "trace-bbbb2222", "name": "pass_fail", "dataType": "CATEGORICAL", "stringValue": "fail", "source": "API", "createdAt": t0.Format(time.RFC3339Nano)}
	goTurn(m, 2)
	if !strings.Contains(annotateText(m), "pass_fail  fail") {
		t.Fatalf("the colleague's score is listed:\n%s", annotateText(m))
	}
	save := func(choice, comment string) {
		selectRow(t, m, "pass_fail")
		pressRun(m, "enter")
		if m.picker != "anenum" {
			t.Fatalf("a category is chosen from a list, got %q", m.picker)
		}
		for i, it := range m.dialogs.Top().Items {
			if it.Label == choice {
				m.dialogs.Top().Cursor = i
			}
		}
		pressRun(m, "enter")
		if m.picker != "aninput" {
			t.Fatalf("then a comment, got %q", m.picker)
		}
		typeLF(m, comment)
		pressRun(m, "enter")
	}
	save("fail", "ignored the failing test")
	save("pass", "second thought")
	mine := langfuse.ScoreID("trace-bbbb2222", "pass_fail", "ana-3f9a")
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.scores) != 2 {
		t.Fatalf("one score of mine and the colleague's: %d", len(f.scores))
	}
	if got := f.scores[mine]; got == nil || got["stringValue"] != "pass" || got["comment"] != "second thought" {
		t.Errorf("my score: %+v", got)
	}
	if got := f.scores["colleague"]; got["stringValue"] != "fail" {
		t.Errorf("theirs is untouched: %+v", got)
	}
	if m.picker != "annotate" {
		t.Errorf("back in the window, got %q", m.picker)
	}
	// the turn's closing line carries the mark and the number of scores
	pressRun(m, "esc")
	m.Render()
	if out := screen(m); !strings.Contains(out, "✎ 2") {
		t.Errorf("the second turn's closing line shows the mark and 2:\n%s", out)
	}
}

func TestANumberOutOfRangeIsRefusedBeforeAnythingIsSentAndWhatWasTypedStays(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-aaaa1111", 1, t0)}
	m := annotateModel(t, s)
	goTurn(m, 1)
	selectRow(t, m, "quality")
	pressRun(m, "enter")
	if m.picker != "aninput" {
		t.Fatalf("a number is typed: %q", m.picker)
	}
	typeLF(m, "7")
	pressRun(m, "enter")
	if m.picker != "aninput" || !strings.Contains(annotateText(m), "between 1 and 5") || m.dialogs.Top().Text != "7" {
		t.Fatalf("the field stays with its message:\n%s", annotateText(m))
	}
	if f.writes() != 0 {
		t.Error("a value that does not fit was sent")
	}
	pressRun(m, "backspace")
	typeLF(m, "4")
	pressRun(m, "enter") // the value is good: now the comment
	if m.picker != "aninput" || m.an.step != "comment" {
		t.Fatalf("the comment step: %q %q", m.picker, m.an.step)
	}
	pressRun(m, "enter") // no comment
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, sc := range f.scores {
		n++
		if sc["value"] != 4.0 || sc["name"] != "quality" {
			t.Errorf("%+v", sc)
		}
	}
	if n != 1 {
		t.Errorf("%d scores", n)
	}
}

func TestWithNoConfigsOneYesOrNoScoreIsOffered(t *testing.T) {
	f, s := newLF(t)
	f.noConfig = true
	f.roots = []map[string]any{lfRoot("trace-aaaa1111", 1, t0)}
	m := annotateModel(t, s)
	goTurn(m, 1)
	if text := annotateText(m); !strings.Contains(text, "user_feedback yes / no") || strings.Contains(text, "quality") {
		t.Errorf("%s", text)
	}
}

func TestAnAnnotatorNameIsMadeOnTheFirstSaveAndKept(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-aaaa1111", 1, t0)}
	m := annotateModel(t, s)
	goTurn(m, 1)
	if config.Load(m.cfgPath()).Trace.Annotator != "" {
		t.Fatal("fixture")
	}
	selectRow(t, m, "pass_fail")
	pressRun(m, "enter")
	pressRun(m, "enter") // pass
	pressRun(m, "enter") // no comment
	name := config.Load(m.cfgPath()).Trace.Annotator
	if name == "" || !strings.Contains(m.toast, name) {
		t.Fatalf("the name %q is saved and shown in %q", name, m.toast)
	}
	if _, err := os.Stat(m.cfgPath()); err != nil {
		t.Fatal(err)
	}
	selectRow(t, m, "pass_fail")
	pressRun(m, "enter")
	m.dialogs.Top().Cursor = 1
	pressRun(m, "enter")
	pressRun(m, "enter")
	if config.Load(m.cfgPath()).Trace.Annotator != name {
		t.Error("the name changed on the second save")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.scores) != 1 {
		t.Errorf("the same person saved twice: one score, got %d", len(f.scores))
	}
}

func TestACommentAndAQueueAndOpeningThePage(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-aaaa1111", 1, t0)}
	m := annotateModel(t, s)
	var opened []string
	m.opn.openURL = func(u string) error { opened = append(opened, u); return nil }
	goTurn(m, 1)
	selectRow(t, m, "Comment on the trace")
	pressRun(m, "enter")
	typeLF(m, "skipped a step")
	pressRun(m, "enter")
	f.mu.Lock()
	if len(f.comments) != 1 || f.comments[0]["content"] != "skipped a step" || f.comments[0]["projectId"] != "proj1" || f.comments[0]["objectId"] != "trace-aaaa1111" {
		t.Errorf("the comment: %+v", f.comments)
	}
	f.mu.Unlock()
	selectRow(t, m, "Add to an annotation queue")
	pressRun(m, "enter")
	if m.picker != "anqueue" || len(m.dialogs.Top().Items) != 2 {
		t.Fatalf("two queues to choose from: %q", m.picker)
	}
	m.dialogs.Top().Cursor = 1
	pressRun(m, "enter")
	f.mu.Lock()
	if len(f.items) != 1 || f.items[0]["queue"] != "q2" || f.items[0]["objectId"] != "trace-aaaa1111" {
		t.Errorf("the queue item: %+v", f.items)
	}
	f.mu.Unlock()
	if m.picker != "annotate" {
		t.Errorf("back in the window: %q", m.picker)
	}
	pressRun(m, "o")
	run(m, nil)
	want := s.BaseURL + "/project/proj1/traces/trace-aaaa1111"
	if len(opened) != 1 || opened[0] != want {
		t.Errorf("opened %v, want %s", opened, want)
	}
}

func TestWhenTheServerIsDownTheFieldKeepsWhatWasTypedAndSaysWhy(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-aaaa1111", 1, t0)}
	m := annotateModel(t, s)
	goTurn(m, 1)
	f.down = true
	selectRow(t, m, "Comment on the trace")
	pressRun(m, "enter")
	typeLF(m, "still here")
	pressRun(m, "enter")
	if m.picker != "aninput" || m.dialogs.Top().Text != "still here" || !strings.Contains(annotateText(m), "the server is busy") {
		t.Fatalf("the field and the reason:\n%s", annotateText(m))
	}
	// the chat is usable: escape goes back to the window and then out
	pressRun(m, "esc")
	if m.picker != "annotate" {
		t.Errorf("esc goes back to the window: %q", m.picker)
	}
	pressRun(m, "esc")
	if m.dialogs.Len() != 0 {
		t.Error("esc closes the window")
	}
	// a server that does not answer at all
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	m2 := annotateModel(t, langfuse.Settings{PublicKey: "pk-lf-app-test-1", SecretKey: "sk-lf-app-test-2", BaseURL: url})
	goTurn(m2, 1)
	if !strings.Contains(annotateText(m2), "the server did not answer") {
		t.Errorf("%s", annotateText(m2))
	}
	if strings.Contains(annotateText(m2), "pk-lf-app-test-1") || strings.Contains(annotateText(m2), "sk-lf-app-test-2") {
		t.Error("a key is on screen")
	}
}

func TestTheWindowFitsA40By10Terminal(t *testing.T) {
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-aaaa1111", 1, t0)}
	m := annotateModel(t, s)
	m.Resize(40, 10)
	goTurn(m, 1)
	out := screen(m)
	lines := strings.Split(out, "\n")
	if len(lines) != 10 {
		t.Fatalf("%d rows:\n%s", len(lines), out)
	}
	for i, ln := range lines {
		if w := len([]rune(ln)); w > 40 {
			t.Errorf("row %d is %d wide: %q", i, w, ln)
		}
	}
	if !strings.Contains(out, "ANNOTATE") {
		t.Errorf("the mode line is visible:\n%s", out)
	}
}

func TestTheSettingsAreReadFromTheAgentFolderAndTheEnvironmentWins(t *testing.T) {
	for _, k := range []string{"LANGFUSE_PUBLIC_KEY", "LANGFUSE_SECRET_KEY", "LANGFUSE_BASE_URL", "LANGFUSE_HOST", "LANGFUSE_TRACING_ENABLED"} {
		t.Setenv(k, "")
	}
	m := newModel(&fakeBackend{})
	m.agentDir = t.TempDir()
	if _, err := m.annotateSettings(); !errors.Is(err, langfuse.NotSetUp) {
		t.Fatalf("nothing set: %v", err)
	}
	if err := os.WriteFile(filepath.Join(m.agentDir, "langfuse.json"), []byte(`{"publicKey":"pk-file","secretKey":"sk-file","baseUrl":"http://127.0.0.1:3001"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := m.annotateSettings()
	if err != nil || s.PublicKey != "pk-file" || s.BaseURL != "http://127.0.0.1:3001" {
		t.Fatalf("%+v %v", s, err)
	}
	t.Setenv("LANGFUSE_PUBLIC_KEY", "pk-env")
	if s, _ := m.annotateSettings(); s.PublicKey != "pk-env" {
		t.Errorf("the environment wins: %+v", s)
	}
	t.Setenv("LANGFUSE_BASE_URL", "http://tracing.example.com")
	if _, err := m.annotateSettings(); err == nil || !strings.Contains(err.Error(), "must be https") {
		t.Errorf("a plain http address elsewhere: %v", err)
	}
}

func TestGAWhileSelectingDoesNothingAndTheKeyIsListed(t *testing.T) {
	f, s := newLF(t)
	m := annotateModel(t, s)
	pressRun(m, "v")
	pressRun(m, "g")
	pressRun(m, "a")
	if m.dialogs.Len() != 0 || len(f.reqs) != 0 {
		t.Error("ga while selecting opened something")
	}
	found := false
	for _, a := range keys.Table() {
		for _, k := range a.Keys {
			found = found || k == "ga"
		}
	}
	if !found {
		t.Error("ga is in the key table")
	}
}

func TestTheAnnotateWindowGolden(t *testing.T) {
	was := time.Local
	time.Local = time.UTC // the times in the window are the reader's local ones
	defer func() { time.Local = was }()
	f, s := newLF(t)
	f.roots = []map[string]any{lfRoot("trace-bbbb2222", 2, t0.Add(10*time.Minute))}
	f.scores["a"] = map[string]any{"id": "a", "traceId": "trace-bbbb2222", "name": "pass_fail", "dataType": "CATEGORICAL", "stringValue": "fail", "source": "API", "createdAt": t0.Add(15 * time.Minute).Format(time.RFC3339Nano)}
	m := annotateModel(t, s)
	m.Resize(100, 30)
	goTurn(m, 2)
	golden.RequireEqual(t, []byte(screen(m)))
}
