package proc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Task 3.4 with real Pi 1.3.0 in a throwaway profile (offline): install a
// package from a local path, see it in creampi's list, update-all, and remove.
// The commands are the ones the Packages tab runs.
func TestInstallUpdateAllAndRemoveAgainstRealPi(t *testing.T) {
	e := harness.New(t)
	work := e.WorkDir
	_ = os.MkdirAll(filepath.Join(work, ".git"), 0o755)
	writeFile(t, filepath.Join(e.AgentDir, "trust.json"), `{"`+work+`": true}`)
	pkg := filepath.Join(e.Root, "localpkg")
	writeFile(t, filepath.Join(pkg, "package.json"), `{"name":"localpkg","version":"0.3.0","pi":{"extensions":["./extensions"],"skills":["./skills"]}}`)
	writeFile(t, filepath.Join(pkg, "extensions", "one.ts"), "export default function (pi: any) { pi.registerCommand(\"lp-one\", { description: \"x\", handler: async () => {} }); }\n")
	writeFile(t, filepath.Join(pkg, "skills", "lp", "SKILL.md"), skillBody("lp"))

	run := func(op packages.Op) string {
		t.Helper()
		r, err := packages.Start(harness.PiPath(t), pi.ChildEnv(e.Environ()), work, op)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		timeout := time.After(90 * time.Second)
	loop:
		for {
			select {
			case l, ok := <-r.Lines:
				if !ok {
					break loop
				}
				out = append(out, l)
			case <-timeout:
				r.Stop()
				t.Fatalf("%s timed out", op.Label())
			}
		}
		if _, err := r.Result(); err != nil {
			t.Fatalf("%s: %v\n%s", op.Label(), err, strings.Join(out, "\n"))
		}
		return strings.Join(out, "\n")
	}

	t.Logf("install: %s", run(packages.Op{Verb: "install", Source: pkg}))
	list := packages.List(settings.Load(e.AgentDir, work))
	if len(list) != 1 || !list[0].Installed || list[0].Version != "0.3.0" || len(list[0].Extensions) != 1 || len(list[0].Skills) != 1 {
		t.Fatalf("after install: %+v", list)
	}

	// Pi loads it
	spc := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
	var args []string
	for _, a := range spc.Args {
		if a != "--no-skills" {
			args = append(args, a)
		}
	}
	spc.Args = args
	r, err := Start(t.Context(), spc)
	if err != nil {
		t.Fatal(err)
	}
	resp, _ := r.Client().Call(t.Context(), map[string]any{"type": "get_commands"})
	r.Stop()
	if !strings.Contains(string(resp.Data), "lp-one") || !strings.Contains(string(resp.Data), "skill:lp") {
		t.Fatalf("Pi did not load the installed package: %s", resp.Data)
	}

	t.Logf("update all: %s", run(packages.Op{Verb: "update", All: true}))
	t.Logf("remove: %s", run(packages.Op{Verb: "remove", Source: pkg}))
	if list = packages.List(settings.Load(e.AgentDir, work)); len(list) != 0 {
		t.Fatalf("after remove: %+v", list)
	}
}
