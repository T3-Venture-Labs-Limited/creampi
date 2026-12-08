package langfuse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	pubKey = "pk-lf-0123456789"
	secKey = "sk-lf-abcdefghijklmnop"
)

// fake is a Langfuse server as its documentation describes it: Basic auth, scores saved by id (the same id replaces), comments,
// annotation queues, configs, one project, and the observations list (optionally without the older trace list).
type fake struct {
	t       *testing.T
	mu      sync.Mutex
	scores  map[string]map[string]any // by id
	comment []map[string]any
	items   []map[string]any
	roots   []map[string]any // observation rows
	oldOnly bool             // a server with only the older trace list: observations answer 404
	reqs    []string
	hits    int
	fail    int // answer this status to every write when set
	redir   bool
}

func newFake(t *testing.T) (*fake, *Client) {
	f := &fake{t: t, scores: map[string]map[string]any{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, New(Settings{PublicKey: pubKey, SecretKey: secKey, BaseURL: srv.URL})
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hits++
	f.reqs = append(f.reqs, r.Method+" "+r.URL.RequestURI())
	if u, p, ok := r.BasicAuth(); !ok || u != pubKey || p != secKey {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"message":"Invalid credentials"}`)
		return
	}
	if f.redir {
		http.Redirect(w, r, "http://elsewhere.invalid/x", http.StatusFound)
		return
	}
	body, _ := io.ReadAll(r.Body)
	var in map[string]any
	_ = json.Unmarshal(body, &in)
	out := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if r.Method == "POST" && f.fail != 0 {
		w.WriteHeader(f.fail)
		fmt.Fprint(w, `{"message":"the project is read only"}`)
		return
	}
	switch {
	case r.URL.Path == "/api/public/projects":
		out(map[string]any{"data": []map[string]any{{"id": "proj1", "name": "p"}}})
	case r.URL.Path == "/api/public/v2/observations":
		if f.oldOnly {
			w.WriteHeader(404)
			fmt.Fprint(w, `{"message":"Not found"}`)
			return
		}
		if r.URL.Query().Get("sessionId") == "" || r.URL.Query().Get("type") != "SPAN" {
			w.WriteHeader(400)
			return
		}
		out(map[string]any{"data": f.roots, "meta": map[string]any{}})
	case r.URL.Path == "/api/public/traces":
		var data []map[string]any
		for _, o := range f.roots {
			data = append(data, map[string]any{"id": o["traceId"], "timestamp": o["startTime"], "metadata": o["metadata"]})
		}
		out(map[string]any{"data": data})
	case r.URL.Path == "/api/public/score-configs":
		out(map[string]any{"data": []map[string]any{
			{"id": "c1", "name": "quality", "dataType": "NUMERIC", "minValue": 1, "maxValue": 5, "isArchived": false},
			{"id": "c2", "name": "pass_fail", "dataType": "CATEGORICAL", "categories": []map[string]any{{"label": "pass", "value": 1}, {"label": "fail", "value": 0}}},
			{"id": "c3", "name": "old", "dataType": "BOOLEAN", "isArchived": true},
		}, "meta": map[string]any{"totalPages": 1}})
	case r.URL.Path == "/api/public/v3/scores":
		var data []map[string]any
		for _, s := range f.scores {
			if s["traceId"] == r.URL.Query().Get("traceId") {
				data = append(data, s)
			}
		}
		out(map[string]any{"data": data})
	case r.URL.Path == "/api/public/scores" && r.Method == "POST":
		id, _ := in["id"].(string)
		s := map[string]any{"id": id, "traceId": in["traceId"], "name": in["name"], "dataType": in["dataType"], "source": "API", "comment": in["comment"], "createdAt": time.Now().UTC().Format(time.RFC3339Nano)}
		if v, ok := in["value"].(float64); ok {
			s["value"] = v
		} else {
			s["stringValue"] = in["value"]
		}
		f.scores[id] = s // the same id replaces
		out(map[string]any{"id": id})
	case r.URL.Path == "/api/public/comments" && r.Method == "POST":
		f.comment = append(f.comment, in)
		out(map[string]any{"id": "cm1"})
	case r.URL.Path == "/api/public/annotation-queues":
		out(map[string]any{"data": []map[string]any{{"id": "q1", "name": "first"}, {"id": "q2", "name": "second"}}})
	case strings.HasPrefix(r.URL.Path, "/api/public/annotation-queues/") && strings.HasSuffix(r.URL.Path, "/items"):
		in["queue"] = strings.Split(r.URL.Path, "/")[4]
		f.items = append(f.items, in)
		out(map[string]any{"id": "i1"})
	default:
		w.WriteHeader(404)
	}
}

func root(trace string, turn int, start time.Time) map[string]any {
	return map[string]any{"traceId": trace, "name": "Agent Input", "startTime": start.UTC().Format(time.RFC3339Nano), "metadata": map[string]any{"turn_number": turn}}
}

// ---- settings ----

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func file(content string) func() ([]byte, error) {
	return func() ([]byte, error) {
		if content == "" {
			return nil, errors.New("no file")
		}
		return []byte(content), nil
	}
}

func TestSettingsAreReadInThePluginsOrderAndTheVariablesWin(t *testing.T) {
	s, err := Load(envOf(nil), file(`{"publicKey":"pk-file","secretKey":"sk-file","baseUrl":"http://127.0.0.1:3001/"}`))
	if err != nil || s.PublicKey != "pk-file" || s.BaseURL != "http://127.0.0.1:3001" {
		t.Fatalf("the file alone: %+v %v", s, err)
	}
	s, err = Load(envOf(map[string]string{"LANGFUSE_PUBLIC_KEY": "pk-env", "LANGFUSE_SECRET_KEY": "sk-env", "LANGFUSE_HOST": "https://lf.example.com"}), file(`{"publicKey":"pk-file","secretKey":"sk-file"}`))
	if err != nil || s.PublicKey != "pk-env" || s.SecretKey != "sk-env" || s.BaseURL != "https://lf.example.com" {
		t.Fatalf("the variables win (LANGFUSE_HOST is accepted): %+v %v", s, err)
	}
	s, _ = Load(envOf(map[string]string{"LANGFUSE_PUBLIC_KEY": "a", "LANGFUSE_SECRET_KEY": "b", "LANGFUSE_BASE_URL": "https://base.example", "LANGFUSE_HOST": "https://host.example"}), file(""))
	if s.BaseURL != "https://base.example" {
		t.Errorf("LANGFUSE_BASE_URL comes before LANGFUSE_HOST: %s", s.BaseURL)
	}
	s, _ = Load(envOf(map[string]string{"LANGFUSE_PUBLIC_KEY": "a", "LANGFUSE_SECRET_KEY": "b"}), file(""))
	if s.BaseURL != DefaultBase {
		t.Errorf("the plugin's default address: %s", s.BaseURL)
	}
}

func TestWithoutKeysOrWithTheSwitchOffTheAnswerIsNotSetUpAndNothingIsSent(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		file string
	}{
		"no keys":          {nil, ""},
		"one key":          {map[string]string{"LANGFUSE_PUBLIC_KEY": "a"}, ""},
		"a broken file":    {nil, `{not json`},
		"the plugin's off": {map[string]string{"LANGFUSE_PUBLIC_KEY": "a", "LANGFUSE_SECRET_KEY": "b", "LANGFUSE_TRACING_ENABLED": "false"}, ""},
	} {
		_, err := Load(envOf(tc.env), file(tc.file))
		var p *Problem
		if !errors.As(err, &p) || p != NotSetUp {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !strings.Contains(NotSetUp.Error(), "LANGFUSE_PUBLIC_KEY") || !strings.Contains(NotSetUp.Error(), "langfuse.json") {
		t.Errorf("it names the settings: %s", NotSetUp)
	}
}

func TestTheAddressMustBeHTTPSOrHTTPOnThisMachine(t *testing.T) {
	for addr, ok := range map[string]bool{
		"https://cloud.langfuse.com": true, "http://127.0.0.1:3001": true, "http://localhost:3000": true, "http://[::1]:3000": true,
		"http://tracing.example.com": false, "http://192.168.1.5:3000": false, "ftp://x.example": false, "not a url": false, "https://": false,
	} {
		err := CheckAddress(addr)
		if (err == nil) != ok {
			t.Errorf("%s: %v", addr, err)
		}
	}
	_, err := Load(envOf(map[string]string{"LANGFUSE_PUBLIC_KEY": "a", "LANGFUSE_SECRET_KEY": "b", "LANGFUSE_BASE_URL": "http://tracing.example.com"}), file(""))
	if err == nil || !strings.Contains(err.Error(), "must be https") {
		t.Errorf("the refusal says why: %v", err)
	}
}

// ---- requests and keys ----

func TestRequestsCarryTheKeysAsBasicAuthAndTheyAreRedactedFromEverythingShown(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	if _, err := c.ProjectID(ctx); err != nil {
		t.Fatal(err)
	}
	// wrong keys: the failure says what the server said and holds neither key
	bad := New(Settings{PublicKey: pubKey, SecretKey: "sk-wrong-wrong-wrong", BaseURL: c.Base()})
	_, err := bad.ProjectID(ctx)
	var api *APIError
	if !errors.As(err, &api) || api.Status != 401 || !strings.Contains(err.Error(), "Invalid credentials") {
		t.Fatalf("a refusal: %v", err)
	}
	for _, e := range []error{err} {
		if strings.Contains(e.Error(), pubKey) || strings.Contains(e.Error(), "sk-wrong") {
			t.Errorf("a key is in %q", e)
		}
	}
	for _, r := range f.reqs {
		if strings.Contains(r, pubKey) || strings.Contains(r, secKey) {
			t.Errorf("a key is in the request line %q", r)
		}
	}
	s := Settings{PublicKey: pubKey, SecretKey: secKey}
	if got := s.Redact("calling with " + pubKey + " and " + secKey); strings.Contains(got, "pk-lf") || strings.Contains(got, "sk-lf") {
		t.Errorf("redaction: %q", got)
	}
	chained := Chain(func(x string) string { return strings.ReplaceAll(x, "other-secret", "‹OTHER›") }, s.Redact, nil)
	if got := chained("other-secret " + secKey); got != "‹OTHER› ‹LANGFUSE_KEY›" {
		t.Errorf("the chain applies each scrubber: %q", got)
	}
}

func TestARedirectIsNotFollowedAndIsReportedAsAFailure(t *testing.T) {
	f, c := newFake(t)
	f.redir = true
	_, err := c.ProjectID(context.Background())
	if !errors.Is(err, ErrNoRedirect) {
		t.Fatalf("a redirect is refused: %v", err)
	}
	f.mu.Lock()
	n := f.hits
	f.mu.Unlock()
	if n != 1 {
		t.Errorf("%d requests: the redirect was followed", n)
	}
	if Down(err) {
		t.Error("a redirect is not 'the server is down'")
	}
}

func TestAServerThatDoesNotAnswerIsSaidSoAndATimeoutEndsTheRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer srv.Close()
	c := New(Settings{PublicKey: pubKey, SecretKey: secKey, BaseURL: srv.URL})
	c.http.Timeout = 50 * time.Millisecond
	start := time.Now()
	err := c.SaveScore(context.Background(), "id", "tr", ScoreConfig{Name: "q", DataType: "BOOLEAN"}, Value{Text: "x"}, "")
	if err == nil || !Down(err) || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("%v", err)
	}
	if time.Since(start) > 250*time.Millisecond {
		t.Errorf("it waited %v", time.Since(start))
	}
	if Timeout != 10*time.Second {
		t.Errorf("the timeout is %v", Timeout)
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	if _, err := New(Settings{PublicKey: pubKey, SecretKey: secKey, BaseURL: url}).ProjectID(context.Background()); !Down(err) {
		t.Errorf("a closed port: %v", err)
	}
}

// ---- finding the trace ----

func TestTheTurnsTraceIsFoundByNumberAndTime(t *testing.T) {
	f, c := newFake(t)
	at := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	f.roots = []map[string]any{root("trace-one", 1, at), root("trace-two", 2, at.Add(5*time.Minute)), root("trace-three", 3, at.Add(10*time.Minute))}
	f.roots = append(f.roots, map[string]any{"traceId": "child", "parentObservationId": "x", "startTime": at.Format(time.RFC3339Nano), "metadata": map[string]any{"turn_number": 3}})
	got, err := c.FindTrace(context.Background(), "sess", TurnRef{Number: 3, At: at.Add(10*time.Minute + 2*time.Second)})
	if err != nil || got.ID != "trace-three" || got.ByTime || got.Short() != "trace-th" {
		t.Fatalf("%+v %v", got, err)
	}
	// the request was for this session's spans, with the fields that are needed
	last := f.reqs[len(f.reqs)-1]
	if !strings.Contains(last, "sessionId=sess") || !strings.Contains(last, "type=SPAN") || !strings.Contains(last, "fields=core%2Cbasic%2Cmetadata") {
		t.Errorf("the request: %s", last)
	}
}

func TestWhenTheNumbersDisagreeTheTraceThatStartedWithThePromptIsTakenAndSaidToBeByTime(t *testing.T) {
	f, c := newFake(t)
	at := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	// a branched session: the prompt is the 2nd here, the plugin counted it as the 5th
	f.roots = []map[string]any{root("early", 1, at.Add(-3*time.Minute)), root("branch", 5, at.Add(3*time.Second)), root("late", 6, at.Add(30*time.Second))}
	got, err := c.FindTrace(context.Background(), "sess", TurnRef{Number: 2, At: at})
	if err != nil || got.ID != "branch" || !got.ByTime {
		t.Fatalf("%+v %v", got, err)
	}
	// a number that matches but started hours away is not taken by number
	f.roots = []map[string]any{root("old", 2, at.Add(-5*time.Hour))}
	if _, err := c.FindTrace(context.Background(), "sess", TurnRef{Number: 2, At: at}); !errors.Is(err, ErrNoTrace) {
		t.Errorf("a trace of the right number far away in time: %v", err)
	}
}

func TestNoTraceYetIsSaidPlainly(t *testing.T) {
	f, c := newFake(t)
	f.roots = nil
	_, err := c.FindTrace(context.Background(), "sess", TurnRef{Number: 1, At: time.Now()})
	if !errors.Is(err, ErrNoTrace) || !strings.Contains(err.Error(), "may not have reached the server") {
		t.Errorf("%v", err)
	}
	// with the prompt's time unknown, only the number can match
	f.roots = []map[string]any{root("t", 4, time.Now())}
	if got, err := c.FindTrace(context.Background(), "sess", TurnRef{Number: 4}); err != nil || got.ID != "t" {
		t.Errorf("by number alone: %+v %v", got, err)
	}
	if _, err := c.FindTrace(context.Background(), "sess", TurnRef{Number: 9}); !errors.Is(err, ErrNoTrace) {
		t.Errorf("a number nobody has: %v", err)
	}
}

func TestAServerWithOnlyTheOlderTraceListStillFindsTheTrace(t *testing.T) {
	f, c := newFake(t)
	at := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	f.oldOnly = true
	f.roots = []map[string]any{root("legacy", 1, at)}
	got, err := c.FindTrace(context.Background(), "sess", TurnRef{Number: 1, At: at})
	if err != nil || got.ID != "legacy" {
		t.Fatalf("%+v %v", got, err)
	}
	if f.reqs[len(f.reqs)-1][:len("GET /api/public/traces")] != "GET /api/public/traces" {
		t.Errorf("the older list was not asked: %v", f.reqs)
	}
}

// ---- scores ----

func TestValuesAreCheckedAgainstTheConfigBeforeAnythingIsSent(t *testing.T) {
	one, five := 1.0, 5.0
	num := ScoreConfig{Name: "quality", DataType: "NUMERIC", Min: &one, Max: &five}
	cat := ScoreConfig{Name: "pass_fail", DataType: "CATEGORICAL", Categories: []string{"pass", "fail"}}
	yn := DefaultConfig()
	txt := ScoreConfig{Name: "notes", DataType: "TEXT"}
	for _, tc := range []struct {
		c    ScoreConfig
		in   string
		want string // the shown value, or "" for a refusal
		msg  string
	}{
		{num, "4", "4", ""}, {num, " 2.5 ", "2.5", ""}, {num, "7", "", "between 1 and 5"}, {num, "0", "", "between 1 and 5"}, {num, "five", "", "needs a number"},
		{cat, "FAIL", "fail", ""}, {cat, "maybe", "", "one of: pass, fail"},
		{yn, "yes", "yes", ""}, {yn, "n", "no", ""}, {yn, "perhaps", "", "yes or no"},
		{txt, "good", "good", ""}, {txt, "  ", "", "needs some text"},
		{ScoreConfig{Name: "x", DataType: "NUMERIC", Min: &one}, "0", "", "at least 1"},
	} {
		v, err := tc.c.Parse(tc.in)
		if tc.want == "" {
			if err == nil || !strings.Contains(err.Error(), tc.msg) {
				t.Errorf("%s %q: %v", tc.c.Name, tc.in, err)
			}
			continue
		}
		if err != nil || tc.c.Show(v) != tc.want {
			t.Errorf("%s %q: %q %v", tc.c.Name, tc.in, tc.c.Show(v), err)
		}
	}
	if k := num.Kind(); k != "number 1–5" {
		t.Errorf("kind %q", k)
	}
	if k := cat.Kind(); k != "pass / fail" {
		t.Errorf("kind %q", k)
	}
}

func TestOnePersonSavingAgainReplacesTheirScoreAndAnotherPersonsIsLeftAlone(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	cfgs, err := c.ScoreConfigs(ctx)
	if err != nil || len(cfgs) != 2 || cfgs[0].Name != "quality" || cfgs[1].Name != "pass_fail" {
		t.Fatalf("archived configs are left out: %+v %v", cfgs, err)
	}
	cat := cfgs[1]
	fail, _ := cat.Parse("fail")
	pass, _ := cat.Parse("pass")
	mine := ScoreID("trace-1", "pass_fail", "ana-3f9a")
	theirs := ScoreID("trace-1", "pass_fail", "ben-91c2")
	if mine == theirs || mine != ScoreID("trace-1", "pass_fail", "ana-3f9a") || strings.ContainsAny(mine, " /:") {
		t.Fatalf("ids: %s %s", mine, theirs)
	}
	if ScoreID("trace-2", "pass_fail", "ana-3f9a") == mine || ScoreID("trace-1", "quality", "ana-3f9a") == mine {
		t.Error("another trace or config has another id")
	}
	if err := c.SaveScore(ctx, theirs, "trace-1", cat, fail, "he said so"); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveScore(ctx, mine, "trace-1", cat, fail, "ignored the failing test"); err != nil {
		t.Fatal(err)
	}
	if err := c.SaveScore(ctx, mine, "trace-1", cat, pass, "on second thought"); err != nil { // changing my mind
		t.Fatal(err)
	}
	scores, err := c.Scores(ctx, "trace-1")
	if err != nil || len(scores) != 2 {
		t.Fatalf("two reviewers, one score each: %+v %v", scores, err)
	}
	by := map[string]Score{}
	for _, s := range scores {
		by[s.ID] = s
	}
	if by[mine].Value.Text != "pass" || by[mine].Comment != "on second thought" || by[theirs].Value.Text != "fail" || by[theirs].Comment != "he said so" {
		t.Errorf("mine %+v theirs %+v", by[mine], by[theirs])
	}
	if by[mine].Source != "API" || by[mine].At.IsZero() {
		t.Errorf("source and time are read back: %+v", by[mine])
	}
	// the numbers and booleans go as numbers, text and categories as strings, with the config's id
	q := cfgs[0]
	v, _ := q.Parse("4")
	if err := c.SaveScore(ctx, "q1", "trace-1", q, v, ""); err != nil {
		t.Fatal(err)
	}
	if got := f.scores["q1"]; got["value"] != 4.0 || got["dataType"] != "NUMERIC" {
		t.Errorf("a number goes as a number: %+v", got)
	}
	if got := f.scores[mine]; got["stringValue"] != "pass" {
		t.Errorf("a category goes as a string: %+v", got)
	}
}

func TestTwoPeopleWithTheSameLoginNameGetDifferentAnnotatorNames(t *testing.T) {
	a, b := NewAnnotator("ubuntu"), NewAnnotator("ubuntu")
	if !strings.HasPrefix(a, "ubuntu-") || len(a) != len("ubuntu-")+4 || a == b {
		t.Errorf("%q %q (they differ by a random suffix: a repeat is 1 in 65,536)", a, b)
	}
	if ScoreID("t", "quality", a) == ScoreID("t", "quality", b) {
		t.Error("two machines, one login name: the scores would replace each other")
	}
	if got := NewAnnotator("Ana María/../x"); strings.ContainsAny(got, " /") || !strings.HasPrefix(got, "AnaMara..x-") {
		t.Errorf("odd characters leave: %q", got)
	}
	if got := NewAnnotator(""); !strings.HasPrefix(got, "user-") {
		t.Errorf("no login name: %q", got)
	}
}

func TestAFailedWriteSaysWhatTheServerSaidAndCommentsAndQueuesWork(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	if err := c.Comment(ctx, "proj1", "trace-1", " the answer skipped a step "); err != nil {
		t.Fatal(err)
	}
	if got := f.comment[0]; got["objectType"] != "TRACE" || got["objectId"] != "trace-1" || got["projectId"] != "proj1" || got["content"] != "the answer skipped a step" {
		t.Errorf("the comment: %+v", got)
	}
	qs, err := c.Queues(ctx)
	if err != nil || len(qs) != 2 || qs[1].Name != "second" {
		t.Fatalf("%+v %v", qs, err)
	}
	if err := c.AddToQueue(ctx, qs[1].ID, "trace-1"); err != nil {
		t.Fatal(err)
	}
	if got := f.items[0]; got["queue"] != "q2" || got["objectId"] != "trace-1" || got["objectType"] != "TRACE" {
		t.Errorf("the item: %+v", got)
	}
	f.fail = 403
	err = c.Comment(ctx, "proj1", "trace-1", "x")
	var api *APIError
	if !errors.As(err, &api) || api.Status != 403 || !strings.Contains(err.Error(), "the project is read only") {
		t.Errorf("the failure: %v", err)
	}
	if Down(err) {
		t.Error("the server said no: it is not down")
	}
}

func TestTheTracePageAddress(t *testing.T) {
	_, c := newFake(t)
	got := c.TraceURL("proj 1", "tr/ace")
	if !strings.HasSuffix(got, "/project/proj%201/traces/tr%2Face") || !strings.HasPrefix(got, "http://127.0.0.1:") {
		t.Errorf("%s", got)
	}
}
