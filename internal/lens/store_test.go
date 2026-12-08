package lens

import (
	"encoding/json"
	"testing"
)

func ev(t *testing.T, s *Store, name, body string) {
	t.Helper()
	s.Apply(name, json.RawMessage(body))
}

const oneErr = `{"files":[{"path":"/r/a.go","diagnostics":[{"severity":"error","message":"boom","line":7,"col":2,"tool":"gopls"},{"severity":"warning","message":"w","line":3}]}]}`

func TestDiagnosticsReplaceAFilesEntries(t *testing.T) {
	s := New()
	ev(t, s, "pilens:diagnostics", oneErr)
	f := s.Files()
	if len(f) != 1 || f[0].Errors() != 1 || f[0].Warnings() != 1 || f[0].FirstLine() != 7 {
		t.Fatalf("%+v", f)
	}
	ev(t, s, "pilens:diagnostics", `{"files":[{"path":"/r/a.go","diagnostics":[{"severity":"warning","message":"only","line":9}]}]}`)
	f = s.Files()
	if len(f) != 1 || f[0].Errors() != 0 || len(f[0].Diags) != 1 || f[0].FirstLine() != 9 {
		t.Fatalf("not replaced: %+v", f)
	}
}

func TestErrorToCleanRemovesTheFile(t *testing.T) {
	s := New()
	ev(t, s, "pilens:diagnostics", oneErr)
	ev(t, s, "pilens:diagnostics", `{"files":[{"path":"/r/a.go","diagnostics":[]}]}`)
	if s.Any() || len(s.Files()) != 0 {
		t.Fatalf("a fixed file stayed: %+v", s.Files())
	}
	if !s.Seen {
		t.Fatal("pi-lens was seen")
	}
}

func TestTouchedMarksPendingUntilTheNextReport(t *testing.T) {
	s := New()
	ev(t, s, "pilens:diagnostics", oneErr)
	ev(t, s, "pilens:files:touched", `{"paths":["/r/a.go","/r/unknown.go"],"reason":"format"}`)
	if f := s.Files(); !f[0].Pending {
		t.Fatal("not pending")
	}
	if len(s.Files()) != 1 {
		t.Fatal("touching an unreported file must not invent an entry")
	}
	ev(t, s, "pilens:diagnostics", oneErr)
	if s.Files()[0].Pending {
		t.Fatal("a new report must clear pending")
	}
}

func TestResetClearsEverything(t *testing.T) {
	s := New()
	ev(t, s, "pilens:diagnostics", oneErr)
	s.Reset()
	if s.Any() || s.Seen {
		t.Fatal("not cleared")
	}
}

func TestOrderErrorsFirstThenWarningsThenPath(t *testing.T) {
	s := New()
	ev(t, s, "pilens:diagnostics", `{"files":[
	 {"path":"/r/z.go","diagnostics":[{"severity":"warning","line":1}]},
	 {"path":"/r/b.go","diagnostics":[{"severity":"error","line":1}]},
	 {"path":"/r/a.go","diagnostics":[{"severity":"warning","line":1}]},
	 {"path":"/r/c.go","diagnostics":[{"severity":"error","line":1},{"severity":"error","line":2}]}]}`)
	var got []string
	for _, f := range s.Files() {
		got = append(got, f.Path)
	}
	want := []string{"/r/c.go", "/r/b.go", "/r/a.go", "/r/z.go"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%v want %v", got, want)
		}
	}
	e, w := s.Totals()
	if e != 3 || w != 2 {
		t.Fatalf("totals %d %d", e, w)
	}
}

func TestGarbageIsIgnored(t *testing.T) {
	s := New()
	ev(t, s, "pilens:diagnostics", `not json`)
	ev(t, s, "pilens:files:touched", `[1,2]`)
	ev(t, s, "something:else", `{}`)
	if s.Any() || s.Seen {
		t.Fatal("garbage changed the state")
	}
	ev(t, s, "pilens:diagnostics", `{"files":[{"path":"","diagnostics":[{"severity":"error","line":1}]}]}`)
	if s.Any() {
		t.Fatal("an entry without a path was kept")
	}
}

func TestFirstLinePrefersTheMostSeriousDiagnostic(t *testing.T) {
	f := File{Diags: []Diag{{Severity: "info", Line: 1}, {Severity: "warning", Line: 5}, {Severity: "error", Line: 9}, {Severity: "error", Line: 0}}}
	if f.FirstLine() != 9 {
		t.Fatal(f.FirstLine())
	}
	if (File{}).FirstLine() != 0 {
		t.Fatal("empty file")
	}
}
