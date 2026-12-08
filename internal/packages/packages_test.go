package packages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

func put(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestListShowsVersionExtensionsSkillsAndFilters(t *testing.T) {
	agent, proj := t.TempDir(), t.TempDir()
	put(t, filepath.Join(agent, "settings.json"), `{"packages":[{"source":"npm:@s/pk@1.2.3","extensions":["extensions/a.ts"]},"npm:missing"]}`)
	put(t, filepath.Join(proj, ".git", "HEAD"), "x")
	put(t, filepath.Join(agent, "trust.json"), `{"`+proj+`": true}`)
	dir := filepath.Join(agent, "npm", "node_modules", "@s", "pk")
	put(t, filepath.Join(dir, "package.json"), `{"name":"@s/pk","version":"1.2.3","pi":{"extensions":["./extensions"],"skills":["./skills"]}}`)
	put(t, filepath.Join(dir, "extensions", "a.ts"), "")
	put(t, filepath.Join(dir, "extensions", "b.ts"), "")
	put(t, filepath.Join(dir, "extensions", "sub", "index.ts"), "")
	put(t, filepath.Join(dir, "extensions", "notes.md"), "")
	put(t, filepath.Join(dir, "skills", "s1", "SKILL.md"), "---\nname: s1\ndescription: d\n---\n")

	pk := List(settings.Load(agent, proj))
	if len(pk) != 2 || pk[0].Version != "1.2.3" || !pk[0].Installed || pk[1].Installed {
		t.Fatalf("%+v", pk)
	}
	var names []string
	for _, e := range pk[0].Extensions {
		names = append(names, e.Name+"="+map[bool]string{true: "on", false: "off"}[e.Enabled])
	}
	if got := strings.Join(names, ","); got != "extensions/a.ts=on,extensions/b.ts=off,extensions/sub/index.ts=off" {
		t.Fatalf("extensions: %s", got)
	}
	if on, all := pk[0].Count("extensions"); on != 1 || all != 3 {
		t.Fatalf("%d/%d", on, all)
	}
	if on, all := pk[0].Count("skills"); on != 1 || all != 1 {
		t.Fatalf("%d/%d", on, all)
	}
}

func TestUpdateAllNeverUpdatesPiItself(t *testing.T) {
	a, err := Op{Verb: "update", All: true}.Args()
	if err != nil || strings.Join(a, " ") != "update --extensions" {
		t.Fatalf("%v %v", a, err)
	}
	for _, op := range []Op{{Verb: "update"}, {Verb: "install"}, {Verb: "remove", Source: " "}, {Verb: "self-update"}} {
		if _, err := op.Args(); err == nil {
			t.Errorf("%+v should be refused (a bare `pi update` updates Pi itself)", op)
		}
	}
	a, _ = Op{Verb: "install", Source: "/x/y", Local: true}.Args()
	if strings.Join(a, " ") != "install /x/y -l" {
		t.Fatalf("%v", a)
	}
}

func TestRunStreamsOutputAndReportsTheExitStatus(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "pi")
	put(t, bin, "#!/bin/sh\necho \"args: $*\"\necho oops 1>&2\n[ \"$1\" = remove ] && exit 3\nexit 0\n")
	for _, c := range []struct {
		op      Op
		wantErr bool
	}{{Op{Verb: "install", Source: "/p"}, false}, {Op{Verb: "remove", Source: "/p"}, true}} {
		r, err := Start(bin, os.Environ(), t.TempDir(), c.op)
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		timeout := time.After(10 * time.Second)
	loop:
		for {
			select {
			case l, ok := <-r.Lines:
				if !ok {
					break loop
				}
				lines = append(lines, l)
			case <-timeout:
				t.Fatal("timeout")
			}
		}
		time.Sleep(50 * time.Millisecond)
		done, err := r.Result()
		if !done || (err != nil) != c.wantErr {
			t.Fatalf("%s: done=%v err=%v", c.op.Label(), done, err)
		}
		if got := strings.Join(lines, "|"); !strings.Contains(got, "args: "+c.op.Verb) || !strings.Contains(got, "oops") {
			t.Fatalf("output %q", got)
		}
	}
}

func TestPiSelfUpdateIsItsOwnCommandAndNoPackageCommandUpdatesPi(t *testing.T) {
	a, err := Op{Verb: "update", Self: true}.Args()
	if err != nil || strings.Join(a, " ") != "update --self" {
		t.Fatalf("%v %v", a, err)
	}
	if got := (Op{Verb: "update", Self: true}).Label(); got != "pi update --self" {
		t.Errorf("label %q", got)
	}
	for _, op := range []Op{{Verb: "update", All: true}, {Verb: "update", Source: "npm:x"}, {Verb: "install", Source: "npm:x"}, {Verb: "remove", Source: "npm:x"}} {
		args, _ := op.Args()
		for _, x := range args {
			if x == "--self" || x == "--all" {
				t.Errorf("%+v must not update Pi: %v", op, args)
			}
		}
		if len(args) == 1 && args[0] == "update" {
			t.Errorf("%+v is a bare `pi update`, which updates Pi", op)
		}
	}
}

func TestAPlainCommandOpIsRunAsItIsAndLabelledWithItsProgram(t *testing.T) {
	op := Op{Verb: "git", Prog: "git", Raw: []string{"-C", "/skills/x", "pull", "--ff-only"}}
	a, err := op.Args()
	if err != nil || strings.Join(a, " ") != "-C /skills/x pull --ff-only" || op.Label() != "git -C /skills/x pull --ff-only" {
		t.Fatalf("%v %v %q", a, err, op.Label())
	}
	if _, err := (Op{Verb: "git"}).Args(); err == nil {
		t.Error("a plain command needs a program and arguments")
	}
}
