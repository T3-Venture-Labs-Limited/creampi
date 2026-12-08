package chat

import (
	"reflect"
	"strings"
	"testing"
)

func TestPartialJSONClosesWhatTheStreamLeftOpen(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     map[string]any
		ok       bool
	}{
		{"whole", `{"path":"a.go"}`, map[string]any{"path": "a.go"}, true},
		{"cut inside a string", `{"path":"a.go","newText":"hello wor`, map[string]any{"path": "a.go", "newText": "hello wor"}, true},
		{"cut inside an escape", `{"path":"a.go","newText":"line1\`, map[string]any{"path": "a.go", "newText": "line1"}, true},
		{"cut inside a unicode escape", `{"newText":"caf\u00`, map[string]any{"newText": "caf"}, true},
		{"a complete escape stays", `{"newText":"a\nb\"c`, map[string]any{"newText": "a\nb\"c"}, true},
		{"cut inside an array of objects", `{"path":"a.go","edits":[{"oldText":"x","newText":"y"},{"oldText":"z","newTe`,
			map[string]any{"path": "a.go", "edits": []any{map[string]any{"oldText": "x", "newText": "y"}, map[string]any{"oldText": "z"}}}, true},
		{"a key with no value yet", `{"path":"a.go","content":`, map[string]any{"path": "a.go", "content": nil}, true},
		{"a key and a colon only after a comma", `{"path":"a.go",`, map[string]any{"path": "a.go"}, true},
		{"a key with no colon", `{"path":"a.go","con`, map[string]any{"path": "a.go"}, true},
		{"cut inside a number", `{"offset":12`, map[string]any{"offset": 12.0}, true},
		{"cut inside true", `{"path":"a","force":tr`, map[string]any{"path": "a"}, true},
		{"a lone minus", `{"path":"a","offset":-`, map[string]any{"path": "a"}, true},
		{"nested object", `{"a":{"b":{"c":"d`, map[string]any{"a": map[string]any{"b": map[string]any{"c": "d"}}}, true},
		{"nothing yet", ``, nil, false},
		{"only the brace", `{`, map[string]any{}, false}, // an empty object is not a result
		{"not an object", `[1,2`, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := PartialJSON(tc.in)
			if ok != tc.ok || (ok && !reflect.DeepEqual(got, tc.want)) {
				t.Errorf("PartialJSON(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// Every prefix of a real call decodes to something sensible: never a panic, and
// the string a member holds only ever grows.
func TestEveryPrefixOfACallDecodesAndTheTextOnlyGrows(t *testing.T) {
	full := `{"path":"internal/a.go","edits":[{"oldText":"a := 1\n\tb := 2","newText":"a := 10\n\tb := \"two\" ✓"}]}`
	last := ""
	for i := 1; i <= len(full); i++ {
		m, ok := PartialJSON(full[:i])
		if !ok {
			continue
		}
		es, _ := m["edits"].([]any)
		if len(es) == 0 {
			continue
		}
		e, _ := es[0].(map[string]any)
		nt, _ := e["newText"].(string)
		if len(nt) < len(last) {
			t.Fatalf("newText shrank at byte %d: %q after %q", i, nt, last)
		}
		last = nt
	}
	if last != "a := 10\n\tb := \"two\" ✓" {
		t.Errorf("the whole text did not come out: %q", last)
	}
}

func TestAPendingEditShowsAGrowingDiffUntilTheFinalOneReplacesIt(t *testing.T) {
	e := newEnv()
	r := NewToolRow("c", "edit", e.clock, e.hl)
	r.SetPartialArgs(`{"path":"a.go","edits":[{"oldText":"a := 1","newText":"a := `)
	got := string(plain(r.Render(80, &e.st, false)))
	if !r.Pending() || !contains2(got, "edit a.go pending ·", "-a := 1", "+a := ") {
		t.Fatalf("pending:\n%s", got)
	}
	r.SetPartialArgs(`{"path":"a.go","edits":[{"oldText":"a := 1","newText":"a := 2\n\tb := 3`)
	more := string(plain(r.Render(80, &e.st, false)))
	if !contains2(more, "b := 3") || strings.Count(more, "\n") <= strings.Count(got, "\n") {
		t.Fatalf("it should have grown:\n%s", more)
	}
	r.SetArgs([]byte(`{"path":"a.go","edits":[{"oldText":"a := 1","newText":"a := 2\n\tb := 3\n\tc := 4"}]}`))
	r.Start()
	final := string(plain(r.Render(80, &e.st, false)))
	if r.Pending() || contains2(final, "pending") || !contains2(final, "c := 4") {
		t.Fatalf("the final arguments replace the preview:\n%s", final)
	}
	// late partial text does nothing once the call has its final arguments
	r.SetPartialArgs(`{"path":"other.go"`)
	if r.Pending() || contains2(string(plain(r.Render(80, &e.st, false))), "other.go") {
		t.Error("a partial update overwrote final arguments")
	}
}

func TestABashCommandAppearsInTheHeaderWhileItIsBeingWritten(t *testing.T) {
	e := newEnv()
	r := NewToolRow("c", "bash", e.clock, e.hl)
	r.SetPartialArgs(`{"command":"go test ./... -run Tes`)
	if got := string(plain(r.Render(80, &e.st, false))); !contains2(got, "$ go test ./... -run Tes") {
		t.Fatalf("header:\n%s", got)
	}
}

func contains2(s string, subs ...string) bool {
	for _, x := range subs {
		if !strings.Contains(s, x) {
			return false
		}
	}
	return true
}
