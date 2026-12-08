package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

// Task 2.4 spike: start Pi with its NORMAL discovery over copies of the real
// replaced-UI extensions and record, per extension, what it does under RPC.
// Run: CREAMPI_SPIKE=1 go test -run TestSpikeReplacedUI -v ./internal/rpc

var npm = os.ExpandEnv("$HOME/.pi/agent/npm/node_modules/")

var replacedUI = []struct {
	name string
	pkg  string // absolute package path (local-path package source)
}{
	{"pi-notify", npm + "pi-notify"},
	{"pi-powerline-footer", npm + "pi-powerline-footer"},
	{"pi-tool-display", npm + "pi-tool-display"},
	{"pi-image-view", npm + "pi-image-view"},
	{"pi-token-speed", npm + "@tian.zuo/pi-token-speed"},
	{"pi-interactive-shell", npm + "pi-interactive-shell"},
	{"pi-subagents", npm + "pi-subagents"},
}

type uiRec struct {
	Method, Key, Text string
	Lines             int
}

func runOne(t *testing.T, pkgs []string, orca bool) (cmds []string, ui []uiRec, stray []string, reqs []string, bashOut string, perr error) {
	e := harness.New(t, harness.Settings(map[string]any{"packages": pkgs}))
	if orca {
		os.MkdirAll(filepath.Join(e.AgentDir, "extensions"), 0o700)
		for _, f := range []string{"orca-agent-status.ts", "orca-prefill.ts", "orca-titlebar-spinner.ts", "codex-900k-aliases.ts"} {
			b, _ := os.ReadFile(os.ExpandEnv("$HOME/.pi/agent/extensions/" + f))
			os.WriteFile(filepath.Join(e.AgentDir, "extensions", f), b, 0o600)
		}
	}
	d := &sink{}
	c, err := Start(Config{Path: harness.PiPath(t), Args: harness.PiArgs("--exclude-tools", "interactive_shell"), Dir: e.WorkDir, Env: e.Environ(), Diag: d})
	if err != nil {
		perr = err
		return
	}
	defer c.Shutdown(2 * time.Second)

	collect := func(until func(Record) bool, dur time.Duration) {
		deadline := time.After(dur)
		for {
			select {
			case r, ok := <-c.Events():
				if !ok {
					return
				}
				if r.Type == "extension_ui_request" {
					var u struct {
						Method, StatusKey, WidgetKey, StatusText, Message string
						WidgetLines                                       []string
					}
					json.Unmarshal(r.Raw, &u)
					k := u.StatusKey + u.WidgetKey
					ui = append(ui, uiRec{Method: u.Method, Key: k, Text: strings.TrimSpace(u.StatusText + u.Message), Lines: len(u.WidgetLines)})
				}
				if until != nil && until(r) {
					return
				}
			case <-deadline:
				return
			}
		}
	}
	collect(nil, 1500*time.Millisecond) // startup chatter

	r, err := c.Call(context.Background(), map[string]any{"type": "get_commands"})
	if err != nil {
		perr = err
		return
	}
	var cm struct {
		Commands []struct {
			Name       string
			SourceInfo struct{ Path string }
		}
	}
	json.Unmarshal(r.Data, &cm)
	for _, x := range cm.Commands {
		cmds = append(cmds, x.Name+"  <- "+filepath.Base(filepath.Dir(x.SourceInfo.Path))+"/"+filepath.Base(x.SourceInfo.Path))
	}

	// A prompt must still settle, and user text must reach the model unchanged.
	if _, err := c.Call(context.Background(), map[string]any{"type": "prompt", "message": "hello spike"}); err != nil {
		perr = err
		return
	}
	collect(func(r Record) bool { return r.Type == "agent_settled" }, 30*time.Second)
	// RPC bash (user_bash handlers of footer extensions).
	br, err := c.Call(context.Background(), map[string]any{"type": "bash", "command": "echo spike-bash"})
	if err == nil {
		bashOut = string(br.Data)
	} else {
		bashOut = "ERR " + err.Error()
	}
	collect(nil, 800*time.Millisecond)
	for _, b := range e.Fake.Requests() {
		reqs = append(reqs, string(b))
	}
	stray = d.lines
	return
}

func TestSpikeReplacedUI(t *testing.T) {
	if os.Getenv("CREAMPI_SPIKE") == "" {
		t.Skip("spike; set CREAMPI_SPIKE=1")
	}
	for _, x := range replacedUI {
		if _, err := os.Stat(x.pkg); err != nil {
			t.Fatalf("missing %s", x.pkg)
		}
	}
	// Baseline: nothing replaced-UI loaded.
	baseCmds, _, _, baseReqs, _, err := runOne(t, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("BASELINE commands: %v", baseCmds)
	userMsg := func(reqs []string) string {
		var out []string
		for _, r := range reqs {
			var q struct {
				Messages []struct {
					Role    string
					Content any
				}
			}
			json.Unmarshal([]byte(r), &q)
			for _, m := range q.Messages {
				if m.Role == "user" {
					out = append(out, fmt.Sprint(m.Content))
				}
			}
		}
		return strings.Join(out, " | ")
	}
	sysLen := func(reqs []string) int {
		n := 0
		for _, r := range reqs {
			var q struct {
				Messages []struct {
					Role    string
					Content any
				}
			}
			json.Unmarshal([]byte(r), &q)
			for _, m := range q.Messages {
				if m.Role == "system" {
					n += len(fmt.Sprint(m.Content))
				}
			}
		}
		return n
	}
	t.Logf("BASELINE user msgs: %s ; system chars: %d", userMsg(baseReqs), sysLen(baseReqs))

	for _, x := range replacedUI {
		cmds, ui, stray, reqs, bash, err := runOne(t, []string{x.pkg}, false)
		t.Logf("=== %s err=%v", x.name, err)
		sort.Strings(cmds)
		t.Logf("  commands: %v", cmds)
		keys := map[string]int{}
		for _, u := range ui {
			keys[u.Method+":"+u.Key]++
		}
		t.Logf("  ui requests: %v", keys)
		for _, u := range ui {
			if u.Method == "notify" || u.Method == "setStatus" {
				t.Logf("    %s %s %q", u.Method, u.Key, u.Text)
			}
		}
		t.Logf("  stray stdout lines: %d %v", len(stray), stray)
		t.Logf("  rpc bash: %.120s", bash)
		t.Logf("  user msgs: %s ; system chars %d (baseline %d)", userMsg(reqs), sysLen(reqs), sysLen(baseReqs))
	}
	// orca + aliases as extension-folder files
	cmds, ui, stray, reqs, bash, err := runOne(t, nil, true)
	t.Logf("=== orca-*.ts + codex-900k-aliases err=%v cmds=%v ui=%d stray=%v bash=%.60s user=%s sys=%d", err, cmds, len(ui), stray, bash, userMsg(reqs), sysLen(reqs))
	for _, u := range ui {
		t.Logf("    %s %s %q", u.Method, u.Key, u.Text)
	}
}

// Tools still run with the tool-wrapping extensions loaded, and
// --exclude-tools interactive_shell really removes the stock tool.
func TestSpikeToolsAndExclusion(t *testing.T) {
	if os.Getenv("CREAMPI_SPIKE") == "" {
		t.Skip("spike; set CREAMPI_SPIKE=1")
	}
	pkgs := []string{npm + "pi-tool-display", npm + "pi-powerline-footer", npm + "pi-image-view", npm + "pi-interactive-shell", npm + "pi-notify"}
	for _, exclude := range []bool{true, false} {
		e := harness.New(t, harness.Settings(map[string]any{"packages": pkgs}))
		d := &sink{}
		args := harness.PiArgs()
		if exclude {
			args = harness.PiArgs("--exclude-tools", "interactive_shell")
		}
		c, err := Start(Config{Path: harness.PiPath(t), Args: args, Dir: e.WorkDir, Env: e.Environ(), Diag: d})
		if err != nil {
			t.Fatal(err)
		}
		call(t, c, map[string]any{"type": "prompt", "message": `CALL bash {"command":"echo tool-ran"};;interactive_shell {"command":"echo hi","mode":"dispatch"}`})
		var results []string
		deadline := time.After(60 * time.Second)
	loop:
		for {
			select {
			case r, ok := <-c.Events():
				if !ok {
					break loop
				}
				if r.Type == "tool_execution_end" {
					results = append(results, string(r.Raw))
				}
				if r.Type == "agent_settled" {
					break loop
				}
			case <-deadline:
				t.Fatal("timeout")
			}
		}
		c.Shutdown(2 * time.Second)
		t.Logf("exclude=%v stray=%v", exclude, d.lines)
		for _, r := range results {
			if len(r) > 300 {
				r = r[:300]
			}
			t.Logf("  %s", r)
		}
	}
}
