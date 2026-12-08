package report

import (
	"fmt"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func base() Input {
	return Input{
		Version: "0.2.0", Commit: "abc1234", PiVersion: "1.5.0", GOOS: "linux", GOARCH: "amd64",
		Getenv:  env(map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "tmux", "TERM_PROGRAM_VERSION": "3.8", "COLORTERM": "truecolor", "TMUX": "/tmp/tmux-1/default,1,0"}),
		Profile: "work", Home: "/home/me",
		Findings: []Line{{"ok", "pi", "/home/me/.local/bin/pi (1.5.0)"}, {"warn", "claims", "session manager records not found"}},
		Optional: []Line{{"ok", "subagents", "found (0.73.1): Subagent fleet"}, {"ok", "openspec", "optional, not found: no OpenSpec panel"}},
	}
}

func TestTheReportHasVersionsSystemTerminalFindingsAndOptionalExtensionsAndNoLog(t *testing.T) {
	out := Build(base())
	for _, want := range []string{
		"- creampi: 0.2.0 (abc1234)", "- Pi: 1.5.0", "- OS: linux/amd64",
		"- Terminal: TERM=xterm-256color, TERM_PROGRAM=tmux, COLORTERM=truecolor", "- tmux: 3.8", "- Profile: work",
		"**Findings for this profile**", "warn  claims", "**Optional extensions**", "subagents   found (0.73.1)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "debug log") {
		t.Errorf("no debug log without --log:\n%s", out)
	}
	if strings.Count(out, "<!-- creampi doctor --report -->") != 1 {
		t.Error("one block")
	}
}

func TestTmuxVersionIsReadFromTheEnvironmentAndOtherwiseUnknownAndNotShownOutsideTmux(t *testing.T) {
	in := base()
	in.Getenv = env(map[string]string{"TMUX": "x", "TERM_PROGRAM": "ghostty"})
	if out := Build(in); !strings.Contains(out, "- tmux: unknown") {
		t.Errorf("tmux answers in its own panes only:\n%s", out)
	}
	in.Getenv = env(map[string]string{"TERM": "xterm"})
	if out := Build(in); strings.Contains(out, "tmux") || !strings.Contains(out, "COLORTERM=(not set)") {
		t.Errorf("outside tmux there is no tmux line, and an unset variable says so:\n%s", out)
	}
}

func TestTheHomeFolderIsShownAsATildeEverywhere(t *testing.T) {
	in := base()
	in.WithLog = true
	in.Log = []string{"2026-11-12 error reading /home/me/projects/x/file.go", "home is /home/me"}
	out := Build(in)
	if strings.Contains(out, "/home/me") {
		t.Errorf("the home folder is in the report:\n%s", out)
	}
	if !strings.Contains(out, "~/.local/bin/pi") || !strings.Contains(out, "~/projects/x/file.go") || !strings.Contains(out, "home is ~") {
		t.Errorf("as ~:\n%s", out)
	}
}

func TestOnlyTheLastFortyLinesOfTheLogAreAddedAndOnlyWithTheFlag(t *testing.T) {
	in := base()
	var log []string
	for i := 1; i <= 100; i++ {
		log = append(log, fmt.Sprintf("logline %03d", i))
	}
	in.Log = log
	if strings.Contains(Build(in), "logline") {
		t.Error("the log is not added without --log")
	}
	in.WithLog = true
	out := Build(in)
	if !strings.Contains(out, "(the last 40 lines)") {
		t.Errorf("heading:\n%s", out)
	}
	n := strings.Count(out, "logline ")
	if n != 40 || !strings.Contains(out, "logline 100") || !strings.Contains(out, "logline 061") || strings.Contains(out, "logline 060") {
		t.Errorf("%d log lines, from 61 to 100 expected", n)
	}
	in.Log = nil
	if out := Build(in); !strings.Contains(out, "(empty)") {
		t.Errorf("an empty log says so:\n%s", out)
	}
}

func TestASecretInTheLogOrAnywhereIsShownByItsName(t *testing.T) {
	in := base()
	in.WithLog = true
	in.Log = []string{"calling with token s3cr3t-value-123 now", "again: s3cr3t-value-123"}
	in.Findings = append(in.Findings, Line{"warn", "x", "the key s3cr3t-value-123 is wrong"})
	in.Scrub = func(s string) string { return strings.ReplaceAll(s, "s3cr3t-value-123", "‹MY_TOKEN›") }
	out := Build(in)
	if strings.Contains(out, "s3cr3t") || strings.Count(out, "‹MY_TOKEN›") != 3 {
		t.Errorf("the secret's name takes its place:\n%s", out)
	}
}

func TestThePackageStartsNoProcess(t *testing.T) {
	fset := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range af.Imports {
			if p := strings.Trim(imp.Path.Value, `"`); p == "os/exec" || p == "net/http" || p == "net" {
				t.Errorf("%s imports %s: the report starts nothing and asks nobody", f, p)
			}
		}
	}
}

func TestAHomeFolderThatIsALinkIsHiddenUnderBothNames(t *testing.T) {
	in := base()
	in.Home = "/home/me"
	in.HomeAlso = []string{"/data/users/me"}
	in.Findings = []Line{{"ok", "pi", "/data/users/me/.local/bin/pi"}, {"ok", "profile", "/home/me/.pi/agent"}}
	out := Build(in)
	if strings.Contains(out, "/data/users/me") || strings.Contains(out, "/home/me") || strings.Count(out, "~/") < 2 {
		t.Errorf("both names of the home folder become ~:\n%s", out)
	}
}
