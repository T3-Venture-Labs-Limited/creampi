package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pack"
)

func extRig(t *testing.T) (extCtx, *bytes.Buffer) {
	t.Helper()
	home := t.TempDir()
	out := &bytes.Buffer{}
	return extCtx{Home: home, Cwd: home, AgentDir: filepath.Join(home, ".pi", "agent"), ConfigPath: filepath.Join(home, "config.json"),
		Store: pack.Store{Dir: filepath.Join(home, "data")}, Out: out}, out
}

func TestExtensionsAreListedAndSwitchedWithoutTouchingTheRestOfTheConfig(t *testing.T) {
	c, out := extRig(t)
	if err := os.WriteFile(c.ConfigPath, []byte(`{"theme":"nord","fromTheFuture":{"a":1},"extensions":{"keepUI":["orca"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	do := func(args ...string) string {
		t.Helper()
		out.Reset()
		if err := extensionsMain(c, args); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out.String()
	}
	line := func(id string) string {
		for _, ln := range strings.Split(do(), "\n") {
			if f := strings.Fields(ln); len(f) > 1 && f[0] == id {
				return f[1]
			}
		}
		return ""
	}
	if line("subagents") != "on" || line("ponytail") != "off" || line("tracing") != "waits" {
		t.Fatalf("defaults:\n%s", do())
	}
	do("on", "ponytail", "pi-lens")
	do("off", "memory")
	if line("ponytail") != "on" || line("lens") != "on" || line("memory") != "off" {
		t.Fatalf("switched:\n%s", do())
	}
	mine := filepath.Join(c.Home, "mine.ts")
	if err := os.WriteFile(mine, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	do("add", "mine.ts")
	do("add", mine) // the same one again
	e := config.Load(c.ConfigPath).Extensions
	if len(e.Extra) != 1 || e.Extra[0] != "~/mine.ts" || len(e.On) != 1 || len(e.Off) != 1 || len(e.KeepUI) != 1 {
		t.Fatalf("%+v", e)
	}
	do("on", "memory")
	do("off", "ponytail")
	do("remove", "~/mine.ts")
	do("use", "pi")
	if !strings.Contains(do(), "uses the Pi on your PATH") {
		t.Fatal("the list says whose extensions run")
	}
	do("use", "creampi")
	if e := config.Load(c.ConfigPath).Extensions; len(e.On)+len(e.Off)+len(e.Extra) != 0 || !e.Own() {
		t.Fatalf("back to the defaults nothing is written: %+v", e)
	}
	if b, _ := os.ReadFile(c.ConfigPath); !strings.Contains(string(b), "fromTheFuture") || !strings.Contains(string(b), "nord") {
		t.Fatalf("other keys changed:\n%s", b)
	}
	for _, bad := range [][]string{{"on"}, {"on", "nope"}, {"add", "gone.ts"}, {"remove", "gone.ts"}, {"use", "x"}, {"install", "lens"}, {"what"}} {
		if err := extensionsMain(c, bad); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}

func TestWhichPiRuns(t *testing.T) {
	c, _ := extRig(t)
	pathPi := func(string) (string, error) { return "/usr/bin/pi", nil }
	noPi := func(string) (string, error) { return "", errors.New("none") }
	offline := func(context.Context, string) (io.ReadCloser, error) { return nil, errors.New("no network") }
	req := planRequest{Store: c.Store, AgentDir: c.AgentDir, Cwd: c.Cwd, Home: c.Home, LookPath: pathPi, Get: offline}

	own := req
	own.Config.Extensions.Source = "pi"
	if p, err := planPi(context.Background(), own); err != nil || p.Path != "/usr/bin/pi" || p.Own || len(p.Args) != 0 {
		t.Fatalf("source pi: %+v %v", p, err)
	}
	p, err := planPi(context.Background(), req)
	if err != nil || p.Path != "/usr/bin/pi" || p.Own || len(p.Notices) != 1 || !strings.Contains(p.Notices[0], "no network") {
		t.Fatalf("without a network creampi still starts, and says so: %+v %v", p, err)
	}
	req.LookPath = noPi
	if _, err := planPi(context.Background(), req); err == nil || !strings.Contains(err.Error(), "no network") {
		t.Fatalf("no Pi at all: %v", err)
	}
	// both installed
	for _, d := range []string{c.Store.ExtDir(), filepath.Join(c.Store.Dir, "pi", pack.PiVersion)} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, ".complete"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p, err = planPi(context.Background(), req)
	if err != nil || !p.Own || p.Path != c.Store.Pi() || len(p.Args) == 0 || p.Args[0] != "--no-extensions" {
		t.Fatalf("%+v %v", p, err)
	}
	exts := planExtensions(p, c.Store, config.File{}, false, c.Home)
	if len(exts) != 6 || exts[0].Name != "pi-subagents" || !strings.HasPrefix(exts[0].Path, c.Store.Dir) {
		t.Fatalf("%+v", exts)
	}
}
