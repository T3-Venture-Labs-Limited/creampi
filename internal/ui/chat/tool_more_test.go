package chat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func rowsOf(e *env, r *ToolRow, width int, expanded bool) string {
	ls := r.Render(width, &e.st, expanded)
	for i := range ls {
		ls[i] = strings.TrimPrefix(ansi.Strip(ls[i]), "│ ")
	}
	return strings.Join(ls, "\n")
}

func TestWebSearchListsTitlesAndAddressesAndCountsResults(t *testing.T) {
	e := newEnv()
	r := e.row("w", "web_search", `{"objective":"how does crush draw tools","search_queries":["charm crush tools","crush tui"]}`)
	r.Start()
	r.End(`{"search_id":"s1","results":[{"url":"https://charm.sh/crush","title":"Crush","excerpts":["x"]},{"url":"https://github.com/charmbracelet/crush","title":"charmbracelet/crush","excerpts":["y"]}]}`, false, 900, nil)
	if h := rowsOf(e, r, 100, false); !strings.HasPrefix(h, "✓ web_search charm crush tools · crush tui 2 results") || strings.Contains(h, "charm.sh") {
		t.Errorf("collapsed:\n%s", h)
	}
	body := rowsOf(e, r, 100, true)
	for _, want := range []string{"Crush", "https://charm.sh/crush", "charmbracelet/crush", "https://github.com/charmbracelet/crush"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q:\n%s", want, body)
		}
	}
	// JSON cut short by the tool still yields the pages that arrived
	cut := e.row("c", "web_search", `{"search_queries":["q"]}`)
	cut.Start()
	cut.End(`{"results":[{"url":"https://a.example/1","title":"One","excerpts":["…"]},{"url":"https://a.example/2","title":"Two","excerpts":["lorem ipsum… [truncated`, false, 1, nil)
	if h := rowsOf(e, cut, 100, false); !strings.Contains(h, "2 results") {
		t.Errorf("cut JSON:\n%s", h)
	}
}

func TestWebFetchAndResearchSummaries(t *testing.T) {
	e := newEnv()
	f := e.row("f", "web_fetch", `{"urls":["https://a.example/x","https://b.example/y"],"objective":"read"}`)
	f.Start()
	f.End(`{"results":[{"url":"https://a.example/x","title":"A"},{"url":"https://b.example/y","title":"B"}]}`, false, 1, nil)
	if h := rowsOf(e, f, 100, false); !strings.Contains(h, "web_fetch https://a.example/x +1 2 pages") {
		t.Errorf("fetch:\n%s", h)
	}
	r := e.row("r", "web_research", `{"query":"what is a2tea"}`)
	r.Start()
	r.End("It bridges A2UI.\n\nSources:\n1. [a2tea](<https://github.com/charmbracelet/a2tea>)\n2. [A2UI](https://a2ui.org)", false, 1, nil)
	if h := rowsOf(e, r, 100, false); !strings.Contains(h, "what is a2tea 2 sources") {
		t.Errorf("research:\n%s", h)
	}
	// an answer with no links falls back to its text
	plain := e.row("p", "web_research", `{"query":"x"}`)
	plain.Start()
	plain.End("No sources found.", false, 1, nil)
	if h := rowsOf(e, plain, 100, true); !strings.Contains(h, "No sources found.") {
		t.Errorf("fallback:\n%s", h)
	}
}

func TestCodemodeRowShowsTheScriptWithoutItsOptionsLineAndItsCallsNest(t *testing.T) {
	e := newEnv()
	code := "// @options: {\"timeout_ms\": 60000}\nconst a = await tools.read({path: 'a.go'});\nconst b = await tools.read({path: 'b.go'});\nreturn a.length + b.length"
	args, _ := json.Marshal(map[string]string{"code": code})
	r := NewToolRow("p1", "codemode", e.clock, e.hl)
	r.SetArgs(args)
	r.Start()
	child := func(id string) *ToolRow {
		c := e.row("p1/"+id, "read", `{"path":"a.go"}`)
		c.Start()
		c.End("package a\n", false, 1, nil)
		return c
	}
	r.End("Script completed in 12ms\n42", false, 12, nil)
	got := rowsOf(e, r, 100, false)
	if !strings.HasPrefix(got, "✓ codemode const a = await tools.read(") || !strings.Contains(got, "3 lines") {
		t.Errorf("header:\n%s", got)
	}
	if strings.Contains(got, "@options") || !strings.Contains(got, "return a.length + b.length") || strings.Contains(got, "Script completed") {
		t.Errorf("collapsed body is the script only, without the options line:\n%s", got)
	}
	if exp := rowsOf(e, r, 100, true); !strings.Contains(exp, "Script completed in 12ms") {
		t.Errorf("expanded adds the output:\n%s", exp)
	}
	c1, c2 := child("1"), child("2")
	pr, c1r, c2r := rowsOf(e, r, 100, false), rowsOf(e, c1, 100, false), rowsOf(e, c2, 100, false)
	ind := func(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }
	if ind(c1r) <= ind(pr) || ind(c1r) != ind(c2r) {
		t.Errorf("both calls are indented under the script:\n%s\n%s\n%s", pr, c1r, c2r)
	}
}

func TestTodoRowShowsTheChecklistAndHowManyAreDone(t *testing.T) {
	e := newEnv()
	r := e.row("t", "todo", `{"action":"update","id":2,"status":"completed"}`)
	r.Start()
	det := `{"action":"update","tasks":[{"id":1,"subject":"write the spec","status":"completed"},{"id":2,"subject":"build it","status":"completed"},{"id":3,"subject":"ship it","status":"in_progress"},{"id":4,"subject":"party","status":"pending"},{"id":5,"subject":"dropped","status":"deleted"}],"nextId":6}`
	r.End("Updated #2", false, 1, json.RawMessage(det))
	got := rowsOf(e, r, 80, false)
	for _, want := range []string{"todo #2 completed 2/4 done", "✓ #1 write the spec", "● #3 ship it", "○ #4 party"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "dropped") {
		t.Errorf("a deleted task is not listed:\n%s", got)
	}
	raw := strings.Join(r.Render(80, &e.st, false), "\n")
	// lipgloss writes the strikethrough attribute (9) with the colour, on every rune of the two done subjects
	if got, want := strings.Count(raw, ";9m"), len("write the spec")+len("build it"); got != want {
		t.Errorf("done items are struck through (%d struck runes, want %d)", got, want)
	}
}
