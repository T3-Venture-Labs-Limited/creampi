package harness

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// realProfileFiles are files in the real profile that must never change
// because of a harness run.
func realProfileStamp() map[string]string {
	h, _ := os.UserHomeDir()
	files := []string{
		filepath.Join(h, ".pi", "agent", "settings.json"),
		filepath.Join(h, ".pi", "agent", "auth.json"),
		filepath.Join(h, ".pi", "agent", "mcp.json"),
	}
	m := map[string]string{}
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			m[f] = st.ModTime().String() + "/" + string(rune(st.Size()))
		}
	}
	return m
}

func TestEnvironIsScrubbed(t *testing.T) {
	t.Setenv("ORCA_FOO", "1")
	t.Setenv("CREAMPI_SOCK", "/x")
	t.Setenv("XDG_CONFIG_HOME", "/real/config")
	e := New(t)
	env := strings.Join(e.Environ(), "\n")
	for _, bad := range []string{"ORCA_FOO", "CREAMPI_SOCK", "/real/config"} {
		if strings.Contains(env, bad) {
			t.Errorf("environment leaks %s", bad)
		}
	}
	for _, want := range []string{"HOME=" + e.Home, "PI_CODING_AGENT_DIR=" + e.AgentDir, "PI_OFFLINE=1"} {
		if !strings.Contains(env, want) {
			t.Errorf("missing %s", want)
		}
	}
}

// TestPiAnswersUnderHarness runs real Pi in RPC mode against the fake model.
func TestPiAnswersUnderHarness(t *testing.T) {
	pi := PiPath(t)
	before := realProfileStamp()
	e := New(t)

	cmd := exec.Command(pi, PiArgs()...)
	cmd.Dir = e.WorkDir
	cmd.Env = e.Environ()
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()

	lines := make(chan string, 256)
	go func() {
		r := bufio.NewReaderSize(stdout, 1<<20)
		for {
			l, err := r.ReadString('\n')
			if l != "" {
				lines <- l
			}
			if err != nil {
				close(lines)
				return
			}
		}
	}()
	io.WriteString(stdin, `{"id":"p","type":"prompt","message":"hello"}`+"\n")

	var sawText, settled bool
	deadline := time.After(60 * time.Second)
	for !settled {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("pi exited early")
			}
			var rec map[string]any
			if json.Unmarshal([]byte(l), &rec) != nil {
				continue
			}
			if rec["type"] == "message_end" && strings.Contains(l, `"ok"`) {
				sawText = true
			}
			if rec["type"] == "agent_settled" {
				settled = true
			}
		case <-deadline:
			t.Fatal("timeout waiting for agent_settled")
		}
	}
	if !sawText {
		t.Error("no assistant text 'ok' seen")
	}
	if len(e.Fake.Requests()) == 0 {
		t.Error("fake model got no request")
	}
	stdin.Close()
	_ = cmd.Wait()

	// The session landed in the temp agent dir, and the real profile files did not change.
	matches, _ := filepath.Glob(filepath.Join(e.AgentDir, "sessions", "*", "*.jsonl"))
	if len(matches) == 0 {
		t.Error("no session file under the temp agent dir")
	}
	after := realProfileStamp()
	for f, v := range before {
		if after[f] != v {
			t.Errorf("real profile file changed: %s", f)
		}
	}
}
