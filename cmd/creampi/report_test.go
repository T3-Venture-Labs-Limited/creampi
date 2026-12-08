package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

// reportRig is a home folder with a profile, a secret and a debug log that holds the secret's value and a path under the home.
func reportRig(t *testing.T) (sys doctor.Env, name string) {
	t.Helper()
	home := t.TempDir()
	state := filepath.Join(home, ".local", "state", "creampi")
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("TERM", "xterm-256color")
	agent := filepath.Join(home, ".pi", "agent")
	if err := os.MkdirAll(agent, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	v := secrets.NewVault(secretsPath(state, "work", agent, home))
	if err := os.MkdirAll(filepath.Dir(v.Path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("RAILWAY_TOKEN", "rw-0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if err := v.Put("DATABASE_URL", "postgres://app:hunter2hunter2@db/prod"); err != nil { // no secret-looking name: the chat does not hide it
		t.Fatal(err)
	}
	log := strings.Join(append(manyLines(60), "12:00:00.000 call with rw-0123456789abcdef failed", "12:00:00.500 connect postgres://app:hunter2hunter2@db/prod refused", "12:00:01.000 read "+home+"/projects/app/main.go"), "\n") + "\n"
	if err := os.WriteFile(filepath.Join(state, "debug.log"), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	return doctor.System(nil, "test"), "work" // reads HOME and PI_CODING_AGENT_DIR set above
}

func manyLines(n int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, "12:00:00.000 filler line "+string(rune('a'+i%26)))
	}
	return out
}

func TestTheReportHidesASecretAndTheHomeFolderInTheLogAndOmitsTheLogUnlessAsked(t *testing.T) {
	sys, name := reportRig(t)
	fs := []doctor.Finding{{Level: doctor.OK, Name: "profile", Text: sys.AgentDir}, {Level: doctor.Warn, Name: "x", Text: "nothing"}}
	opt := []doctor.Finding{{Level: doctor.OK, Name: "subagents", Text: "found (0.73.1): Subagent fleet"}}

	plain := buildReport(sys, name, append(fs, opt...), opt, false)
	if strings.Contains(plain, "debug log") || strings.Contains(plain, "filler") {
		t.Errorf("no log without --log:\n%s", plain)
	}
	if strings.Contains(plain, sys.Home) || !strings.Contains(plain, "~/.pi/agent") {
		t.Errorf("the home folder is shown as ~:\n%s", plain)
	}
	if !strings.Contains(plain, "subagents   found (0.73.1)") || strings.Count(plain, "subagents") != 1 {
		t.Errorf("an optional extension is listed once, in its own section:\n%s", plain)
	}

	full := buildReport(sys, name, append(fs, opt...), opt, true)
	if strings.Contains(full, "rw-0123456789abcdef") || !strings.Contains(full, "call with ‹RAILWAY_TOKEN› failed") {
		t.Errorf("the secret's name replaces its value:\n%s", full)
	}
	if strings.Contains(full, "hunter2hunter2") || !strings.Contains(full, "connect ‹DATABASE_URL› refused") {
		t.Errorf("a value is hidden whatever its variable is called:\n%s", full)
	}
	if strings.Contains(full, sys.Home) || !strings.Contains(full, "read ~/projects/app/main.go") {
		t.Errorf("a path under the home folder begins with ~:\n%s", full)
	}
	if n := strings.Count(full, "filler line"); n != 37 { // 40 lines: 3 of them are the three lines above
		t.Errorf("the last 40 lines: %d filler lines", n)
	}
}

func TestReportFlagsAreReadFromDoctorsArguments(t *testing.T) {
	for _, tc := range []struct {
		args        []string
		report, log bool
	}{
		{nil, false, false},
		{[]string{"--profile", "work"}, false, false},
		{[]string{"--report"}, true, false},
		{[]string{"--report", "--profile", "work"}, true, false},
		{[]string{"--log", "--report"}, true, true},
		{[]string{"--log"}, false, false}, // a log without a report is nothing
	} {
		if r, l := reportFlags(tc.args); r != tc.report || l != tc.log {
			t.Errorf("%v: report %v log %v", tc.args, r, l)
		}
	}
}

func TestTheGuideIsWrittenForThisBuildAndHandedToTheCompanionUnlessSwitchedOff(t *testing.T) {
	home := t.TempDir()
	env := guideEnv(home, config.File{}, nil)
	if len(env) != 1 || !strings.HasPrefix(env[0], "CREAMPI_SKILL_DIR=") {
		t.Fatalf("on by default: %v", env)
	}
	dir := strings.TrimPrefix(env[0], "CREAMPI_SKILL_DIR=")
	b, err := os.ReadFile(filepath.Join(dir, "creampi", "SKILL.md"))
	if err != nil || !strings.Contains(string(b), "# creampi "+version) {
		t.Fatalf("the skill is for this build: %v\n%s", err, b)
	}
	if !strings.HasPrefix(dir, filepath.Join(home, ".local", "share", "creampi", "skills")) {
		t.Errorf("in creampi's data folder: %s", dir)
	}
	off := false
	if env := guideEnv(t.TempDir(), config.File{AgentGuide: &off}, nil); len(env) != 0 {
		t.Errorf("agentGuide false gives nothing: %v", env)
	}
	on := true
	if env := guideEnv(t.TempDir(), config.File{AgentGuide: &on}, nil); len(env) != 1 {
		t.Errorf("agentGuide true is on: %v", env)
	}
	// a folder that cannot be written means no skill, and no failure
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, ".local"), []byte("a file where a folder should be"), 0o600); err != nil {
		t.Fatal(err)
	}
	if env := guideEnv(blocked, config.File{}, nil); len(env) != 0 {
		t.Errorf("a failed write gives no variable: %v", env)
	}
}

func TestTheDebugLogHidesTheLangfuseKeysFromTheEnvironmentTheSecretsAndTheFile(t *testing.T) {
	t.Setenv("LANGFUSE_PUBLIC_KEY", "")
	t.Setenv("LANGFUSE_SECRET_KEY", "")
	agent := t.TempDir()
	if err := os.WriteFile(filepath.Join(agent, "langfuse.json"), []byte(`{"publicKey":"pk-lf-from-file-1","secretKey":"sk-lf-from-file-2","baseUrl":"http://tracing.example.com"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	v := secrets.NewVault(filepath.Join(t.TempDir(), "k.env"))
	scrub := langfuseScrub(v, agent)
	line := "request with pk-lf-from-file-1 and sk-lf-from-file-2"
	got := scrub(line)
	if strings.Contains(got, "from-file") || !strings.Contains(got, "‹LANGFUSE_KEY›") {
		t.Errorf("the file's keys (the address is refused, the keys are still hidden): %q", got)
	}
	t.Setenv("LANGFUSE_PUBLIC_KEY", "pk-lf-from-env-3")
	t.Setenv("LANGFUSE_SECRET_KEY", "sk-lf-from-env-4")
	scrub = langfuseScrub(v, agent)
	if got := scrub("pk-lf-from-env-3 sk-lf-from-env-4"); strings.Contains(got, "from-env") {
		t.Errorf("the environment's keys: %q", got)
	}
	if got := langfuseScrub(v, t.TempDir())("nothing to hide here"); got != "nothing to hide here" {
		t.Errorf("no keys, no change: %q", got)
	}
}
