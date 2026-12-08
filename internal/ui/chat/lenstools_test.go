package chat

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
)

type lensCase struct {
	name, args, result, details string
}

var lensCases = []lensCase{
	{"lens_diagnostics", `{"source":"lsp","scope":"paths","paths":["internal/rpc/frame.go","internal/rpc/client.go"]}`,
		"Files checked: 2\nTotal diagnostics: 3\n/r/internal/rpc/frame.go:42:2: error[compiler]: undefined: x\n/r/a.go:1:1: warning: w\n/r/b.go:2:2: warning: w2",
		`{"totalDiagnostics":3,"filesChecked":2}`},
	{"lens_diagnostics", `{"path":"main.go"}`, "No diagnostics found.", `{"totalDiagnostics":0,"filesChecked":1}`},
	{"lsp_navigation", `{"operation":"references","filePath":"internal/pi/index.go","line":12,"character":6}`,
		"internal/pi/index.go:12:6\ninternal/ui/app/sessions.go:30:14\ninternal/pi/search.go:7:3", ``},
	{"ast_grep_search", `{"pattern":"fmt.Errorf($$$)","lang":"go"}`, "internal/a.go:10: fmt.Errorf(\"x\")\ninternal/b.go:20: fmt.Errorf(\"y\")", ``},
	{"ast_grep_replace", `{"pattern":"old($A)","rewrite":"new($A)","lang":"go"}`, "2 files would change", ``},
	{"ast_grep_outline", `{"path":"internal/pi/index.go"}`, "type Summary struct\nfunc Scan\nfunc ScanAll\nfunc summarize", ``},
	{"module_report", `{"path":"internal/pi/index.go","view":"summary"}`, "{\"path\":\"internal/pi/index.go\",\"entries\":[]}\nrecommended reads: 3", ``},
	{"read_symbol", `{"path":"internal/pi/index.go","symbol":"Scan"}`, "func Scan(dir string, cache Cache) []Summary {\n\tfiles := ListSessions(dir)\n\treturn scanFiles(files, cache)\n}", ``},
	{"read_enclosing", `{"path":"internal/pi/index.go","line":42}`, "func summarize(file string) {\n\treturn\n}", ``},
	{"symbol_search", `{"query":"authenticate user","lang":"go"}`, "internal/auth/user.go  score 9.1\ninternal/auth/token.go  score 4.2\ninternal/web/login.go  score 3.3", ``},
	{"project_report", `{"focus":"session manager"}`, "Hubs: internal/pi/index.go\nEntry points: cmd/creampi/main.go", ``},
}

func renderCase(e *env, c lensCase, expanded bool) string {
	r := e.row("c-"+c.name, c.name, c.args)
	r.Start()
	var d []byte
	if c.details != "" {
		d = []byte(c.details)
	}
	r.End(c.result, false, 120, d)
	return string(plain(r.Render(90, &e.st, expanded)))
}

func TestEveryLensToolHasACollapsedSummaryRow(t *testing.T) {
	e := newEnv()
	var all strings.Builder
	for _, c := range lensCases {
		out := renderCase(e, c, false)
		all.WriteString(out)
		all.WriteString("\n")
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(lines) > 3 {
			t.Errorf("%s collapsed is %d lines:\n%s", c.name, len(lines), out)
		}
		if !strings.Contains(out, "✓ "+c.name) {
			t.Errorf("%s: no head:\n%s", c.name, out)
		}
	}
	golden.RequireEqual(t, []byte(all.String()))
}

func TestSummariesUseDetailsNumbers(t *testing.T) {
	e := newEnv()
	if out := renderCase(e, lensCases[0], false); !strings.Contains(out, "3 diagnostics in 2 files") {
		t.Fatalf("\n%s", out)
	}
	if out := renderCase(e, lensCases[1], false); !strings.Contains(out, "clean · 1 file checked") {
		t.Fatalf("\n%s", out)
	}
	if out := renderCase(e, lensCases[9], false); !strings.Contains(out, "3 lines") {
		t.Fatalf("\n%s", out)
	}
}

func TestExpandingShowsTheFullResult(t *testing.T) {
	e := newEnv()
	out := renderCase(e, lensCases[0], true)
	for _, want := range []string{"error[compiler]: undefined: x", "a.go:1:1", "b.go:2:2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestLensErrorShowsTheErrorLine(t *testing.T) {
	e := newEnv()
	r := e.row("c1", "read_symbol", `{"path":"x.go","symbol":"Nope"}`)
	r.Start()
	r.End("symbol not found: Nope\ntried 3 files", true, 5, nil)
	out := string(plain(r.Render(80, &e.st, false)))
	if !strings.Contains(out, "× read_symbol x.go Nope") || !strings.Contains(out, "symbol not found: Nope") {
		t.Fatalf("\n%s", out)
	}
}

func TestRunningLensRowHasNoBodyYet(t *testing.T) {
	e := newEnv()
	r := e.row("c1", "symbol_search", `{"query":"q"}`)
	r.Start()
	out := string(plain(r.Render(80, &e.st, false)))
	if strings.Count(out, "\n") != 1 || !strings.Contains(out, "symbol_search q") {
		t.Fatalf("\n%s", out)
	}
}

func TestEmptyResultSaysNoOutput(t *testing.T) {
	e := newEnv()
	r := e.row("c1", "ast_grep_search", `{"pattern":"zzz"}`)
	r.Start()
	r.End("", false, 5, nil)
	if out := string(plain(r.Render(80, &e.st, false))); !strings.Contains(out, "no output") {
		t.Fatalf("\n%s", out)
	}
}
