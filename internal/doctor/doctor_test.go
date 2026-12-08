package doctor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fsys map[string]string

func (f fsys) read(p string) ([]byte, error) {
	if v, ok := f[p]; ok {
		return []byte(v), nil
	}
	return nil, os.ErrNotExist
}

func env(files fsys, tools map[string]string, vars map[string]string) Env {
	return Env{
		Getenv: func(k string) string { return vars[k] },
		LookPath: func(n string) (string, error) {
			if p, ok := tools[n]; ok {
				return p, nil
			}
			return "", errors.New("not found")
		},
		ReadFile:  files.read,
		Stat:      func(p string) (os.FileInfo, error) { return os.Stat(os.TempDir()) },
		EvalLinks: func(p string) (string, error) { return p, nil },
		Home:      "/home/u", AgentDir: "/home/u/.pi/agent", Bridge: []byte("bridge"), Version: "0.1.0-test",
	}
}

func find(fs []Finding, name string) (Finding, bool) {
	for _, f := range fs {
		if f.Name == name {
			return f, true
		}
	}
	return Finding{}, false
}

func TestHealthySetup(t *testing.T) {
	fs := fsys{
		"/opt/pi/package.json":                           `{"name":"pi","version":"1.4.0"}`,
		"/home/u/.pi/agent/settings.json":                `{"packages":["npm:pi-memory"]}`,
		"/home/u/.local/share/creampi/creampi-bridge.ts": "bridge",
	}
	tools := map[string]string{"pi": "/opt/pi/pi", "wl-copy": "/x", "wl-paste": "/x", "xdg-open": "/x", "git": "/x", "notify-send": "/x", "xclip": "/x"}
	out := Run(env(fs, tools, map[string]string{"TERM": "xterm-ghostty", "COLORTERM": "truecolor"}))
	if Worst(out) != OK {
		t.Fatalf("expected all ok:\n%s", Format(out))
	}
	if f, _ := find(out, "pi"); !strings.Contains(f.Text, "1.4.0") {
		t.Fatalf("pi finding %+v", f)
	}
	if _, ok := find(out, "pi-memory"); !ok {
		t.Error("pi-memory should be noted")
	}
}

func TestProblemsAreNamed(t *testing.T) {
	out := Run(env(fsys{
		"/home/u/.pi/agent/settings.json":                `{broken`,
		"/home/u/.local/share/creampi/creampi-bridge.ts": "an older bridge",
		"/opt/pi/package.json":                           `{"version":"1.3.0"}`,
	}, map[string]string{"pi": "/opt/pi/pi"}, map[string]string{"TERM": "dumb"}))
	for name, want := range map[string]Level{"settings": Fail, "extension": Warn, "pi": Warn, "terminal": Fail, "wl-copy": Warn} {
		f, ok := find(out, name)
		if !ok || f.Level != want {
			t.Errorf("%s: %+v ok=%v", name, f, ok)
		}
	}
	if Worst(out) != Fail {
		t.Error("worst should be FAIL")
	}
	if f, _ := find(out, "pi"); !strings.Contains(f.Text, "1.3.0") || !strings.Contains(f.Text, "1.4.0") {
		t.Errorf("version mismatch not explained: %q", f.Text)
	}
}

func TestPiMissingIsAFailure(t *testing.T) {
	out := Run(env(fsys{}, map[string]string{}, map[string]string{"TERM": "xterm"}))
	if f, _ := find(out, "pi"); f.Level != Fail {
		t.Fatalf("%+v", f)
	}
}

func TestTmuxPassthroughIsReadFromTheConfigFile(t *testing.T) {
	base := func(conf string) []Finding {
		f := fsys{}
		if conf != "" {
			f["/home/u/.tmux.conf"] = conf
		}
		return Run(env(f, map[string]string{"pi": "/p/pi"}, map[string]string{"TERM": "tmux-256color", "TMUX": "/x,1,0"}))
	}
	if f, _ := find(base("set -g allow-passthrough all\n"), "tmux"); f.Level != OK {
		t.Errorf("all: %+v", f)
	}
	if f, _ := find(base("set -g mouse on\n"), "tmux"); f.Level != Warn || !strings.Contains(f.Text, "not set") {
		t.Errorf("unset: %+v", f)
	}
	if f, _ := find(base("set -g allow-passthrough off\n"), "tmux"); f.Level != Warn {
		t.Errorf("off: %+v", f)
	}
	if _, ok := find(Run(env(fsys{}, nil, map[string]string{"TERM": "xterm"})), "tmux"); ok {
		t.Error("tmux is only mentioned inside tmux")
	}
}

// The static promise: this package must not be able to start a program.
func TestDoctorImportsNoProcessPackage(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(".", "doctor.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, banned := range []string{`"os/exec"`, "exec.Command", "syscall.Exec"} {
		if strings.Contains(string(b), banned) {
			t.Fatalf("doctor.go contains %s", banned)
		}
	}
}

func TestModeLineGlyphsAreNotedAndPlainIsRecognised(t *testing.T) {
	run := func(conf string) Finding {
		f := fsys{}
		if conf != "" {
			f["/home/u/.config/creampi/config.json"] = conf
		}
		out := Run(env(f, map[string]string{"pi": "/p/pi"}, map[string]string{"TERM": "xterm"}))
		got, ok := find(out, "mode line")
		if !ok {
			t.Fatalf("no mode line note:\n%s", Format(out))
		}
		return got
	}
	for _, conf := range []string{"", `{}`, `{"modeLineGlyphs":"powerline"}`} {
		if f := run(conf); f.Level != OK || !strings.Contains(f.Text, "patched (Nerd) font") || !strings.Contains(f.Text, "plain") {
			t.Errorf("%q: %+v", conf, f)
		}
	}
	if f := run(`{"modeLineGlyphs":"plain"}`); f.Level != OK || !strings.Contains(f.Text, "plain glyphs") || strings.Contains(f.Text, "Nerd") {
		t.Errorf("plain: %+v", f)
	}
}

func TestMacChecksMacHelpersNotLinuxOnes(t *testing.T) {
	tools := map[string]string{"pi": "/opt/pi/pi", "pbcopy": "/x", "osascript": "/x", "open": "/x", "git": "/x"}
	e := env(fsys{"/opt/pi/package.json": `{"version":"1.4.0"}`}, tools, map[string]string{"TERM": "xterm-256color"})
	e.GOOS = "darwin"
	out := Run(e)
	for _, want := range []string{"pbcopy", "osascript", "open"} {
		if f, ok := find(out, want); !ok || f.Level != OK {
			t.Errorf("a Mac report must check %q and find it: %+v", want, f)
		}
	}
	for _, not := range []string{"wl-copy", "xclip", "notify-send", "xdg-open"} {
		if _, ok := find(out, not); ok {
			t.Errorf("a Mac report must not check %q", not)
		}
	}
}

func TestANewerPiIsFineAndAnOlderOneIsWarned(t *testing.T) {
	for ver, want := range map[string]Level{"1.4.0": OK, "1.4.2": OK, "1.5.0": OK, "2.0.0": OK, "1.3.9": Warn, "1.10.0": OK, "1.4.0-beta.1": OK} {
		out := Run(env(fsys{"/opt/pi/package.json": `{"version":"` + ver + `"}`}, map[string]string{"pi": "/opt/pi/pi"}, nil))
		if f, _ := find(out, "pi"); f.Level != want {
			t.Errorf("Pi %s: %v (%s), want %v", ver, f.Level, f.Text, want)
		}
	}
}

func TestPiVersionIsReadFromItsPackageFileAndIsEmptyWhenPiIsMissing(t *testing.T) {
	e := env(fsys{"/opt/pi/package.json": `{"name":"pi","version":"1.5.0"}`}, map[string]string{"pi": "/opt/pi/pi"}, nil)
	if got := PiVersion(e); got != "1.5.0" {
		t.Errorf("version %q", got)
	}
	if got := PiVersion(env(fsys{}, map[string]string{}, nil)); got != "" {
		t.Errorf("no pi on PATH: %q", got)
	}
}
