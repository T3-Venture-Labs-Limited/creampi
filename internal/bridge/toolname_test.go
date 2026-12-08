package bridge

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/proc"
)

// Task 2.1 (design X2): can a tool registered by creampi's own extension, loaded
// first, take the name `interactive_shell` while pi-interactive-shell is also
// installed? The test records what Pi 1.3.0 does in three setups (design X2a):
// A fails to start (hard conflict), B shows core's exclusion hides the name, and
// C shows that `shell` works next to the stock extension.
func TestInteractiveShellToolNameExperiment(t *testing.T) {
	pkg := filepath.Join(os.Getenv("HOME"), ".pi/agent/npm/node_modules/pi-interactive-shell")
	if _, err := os.Stat(pkg); err != nil {
		t.Skip("pi-interactive-shell is not installed")
	}
	mine := func(name string) string {
		dir := t.TempDir()
		f := filepath.Join(dir, "creampi-tool.ts")
		body := `import { Type } from "typebox";
export default function (pi: any) {
	pi.registerTool({
		name: "` + name + `",
		label: "creampi shell",
		description: "CREAMPI-OWN-TOOL-DESCRIPTION",
		parameters: Type.Object({ command: Type.Optional(Type.String()) }),
		async execute() { return { content: [{ type: "text", text: "ok" }], details: {} }; },
	});
}
`
		if err := os.WriteFile(f, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	type setup struct {
		label   string
		tool    string
		stock   bool
		exclude bool
	}
	for _, s := range []setup{
		{"A: own interactive_shell first, stock loaded", "interactive_shell", true, false},
		{"B: own interactive_shell, stock not loaded (control)", "interactive_shell", false, false},
		{"C: own shell, stock loaded, stock tool excluded", "shell", true, true},
	} {
		var hopts []harness.Option
		if s.stock {
			hopts = append(hopts, harness.Settings(map[string]any{"packages": []string{pkg}}))
		}
		extra := []string{"-e", mine(s.tool)}
		if s.exclude {
			extra = append(extra, "--exclude-tools", "interactive_shell")
		}
		g, startErr := tryStart(t, hopts, extra...)
		if startErr != nil {
			t.Logf("%s\n   Pi did not start: %v", s.label, startErr)
			if s.label[0] == 'A' && !strings.Contains(startErr.Error(), `Tool "interactive_shell" conflicts with`) {
				t.Errorf("setup A failed for another reason: %v", startErr)
			}
			continue
		}
		if s.label[0] == 'A' {
			t.Errorf("setup A: Pi started, but the recorded behaviour (design X2a) is a hard conflict")
		}
		var errs []string
		deadline := time.After(6 * time.Second)
	collect:
		for {
			select {
			case rec, ok := <-g.r.Client().Events():
				if !ok {
					break collect
				}
				if strings.Contains(rec.Type, "error") || strings.Contains(string(rec.Raw), "conflict") {
					errs = append(errs, string(rec.Raw))
				}
			case <-deadline:
				break collect
			}
		}
		prompt(t, g, "hello")
		reqs := g.e.Fake.Requests()
		var body struct {
			Tools []struct {
				Function struct {
					Name        string `json:"name"`
					Description string `json:"description"`
				} `json:"function"`
			} `json:"tools"`
		}
		if len(reqs) > 0 {
			_ = json.Unmarshal(reqs[len(reqs)-1], &body)
		}
		var declared []string
		desc := ""
		for _, tl := range body.Tools {
			declared = append(declared, tl.Function.Name)
			if tl.Function.Name == s.tool {
				desc = tl.Function.Description
			}
		}
		own := strings.Contains(desc, "CREAMPI-OWN-TOOL-DESCRIPTION")
		switch s.label[0] {
		case 'B': // core always passes --exclude-tools interactive_shell, so that name never reaches the model
			if len(desc) != 0 {
				t.Errorf("B: interactive_shell reached the model although core excludes it")
			}
		case 'C':
			if !own || !contains(declared, "shell") || contains(declared, "interactive_shell") {
				t.Errorf("C: want creampi's own `shell` declared and the stock tool absent: declared=%v own=%v", declared, own)
			}
			if len(errs) != 0 {
				t.Errorf("C: extension errors: %v", errs)
			}
		}
		raw := string(g.rpc(t, map[string]any{"type": "get_commands"}))
		t.Logf("%s\n   declared tools: %v\n   %q description is creampi's own: %v (len %d)\n   extension errors: %d %v\n   stock commands present: %v",
			s.label, declared, s.tool, own, len(desc), len(errs), errs, strings.Contains(raw, "spawn") || strings.Contains(raw, "interactive-shell"))
	}
}

// tryStart is startWith that reports a start failure instead of failing the test.
func tryStart(t *testing.T, hopts []harness.Option, extra ...string) (*rig, error) {
	t.Helper()
	e := harness.New(t, hopts...)
	args := append([]string{"--no-skills", "--provider", "fake", "--model", "fake-1"}, extra...)
	r, err := proc.Start(context.Background(), proc.Spec{
		PiPath: harness.PiPath(t), Cwd: e.WorkDir, Env: pi.ChildEnv(e.Environ()), Args: args,
		Target:   pi.Target{New: true, ID: pi.NewID()},
		QuitWait: func() time.Duration { return time.Second },
	})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { r.Stop() })
	return &rig{e: e, r: r}, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
