package pack

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestRealInstall downloads everything, as a new user's first start does. It needs the network: set CREAMPI_TEST_DOWNLOAD
// to a folder to run it.
func TestRealInstall(t *testing.T) {
	dir := os.Getenv("CREAMPI_TEST_DOWNLOAD")
	if dir == "" {
		t.Skip("set CREAMPI_TEST_DOWNLOAD to a folder to download the real set")
	}
	s := Store{Dir: dir}
	began := time.Now()
	last := ""
	if err := s.Install(context.Background(), HTTPGet, func(m string) { last = m }); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s in %v, last said %q", dir, time.Since(began).Round(time.Second), last)
	for _, it := range Items() {
		for _, e := range append(append(append([]string{}, it.entries...), it.skills...), it.prompts...) {
			if p := s.Root(it) + "/" + e; !exists(p) {
				t.Errorf("%s: %s is not there", it.ID, p)
			}
		}
	}
}

// TestRealSetLoads starts the downloaded Pi with the downloaded set, in an empty home, and asks what it has. Run it after
// changing a version (see TestRealInstall).
func TestRealSetLoads(t *testing.T) {
	dir := os.Getenv("CREAMPI_TEST_DOWNLOAD")
	s := Store{Dir: dir}
	if dir == "" || !s.Ready() {
		t.Skip("run TestRealInstall with CREAMPI_TEST_DOWNLOAD first")
	}
	home := t.TempDir()
	all := Choice{}
	for _, it := range Items() {
		all.On = append(all.On, it.ID)
	}
	l := s.Launch(all, true, home, home, home)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Pi(), append([]string{"--mode", "rpc", "--no-session"}, l.Args...)...)
	cmd.Dir = home
	cmd.Env = append([]string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "PI_OFFLINE=1", "PI_CODING_AGENT_DIR=" + home, "PI_MEMORY_DIR=" + home + "/mem"}, l.Env...)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = cmd.Wait() }()
	_, _ = in.Write([]byte(`{"type":"get_commands","id":"1"}` + "\n"))
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, 8<<20)
	for sc.Scan() {
		var r struct {
			ID, Type, Error string
			Path            string `json:"extensionPath"`
			Data            struct {
				Commands []struct{ Name string }
			}
		}
		_ = json.Unmarshal(sc.Bytes(), &r)
		if r.Type == "extension_error" {
			t.Errorf("%s: %s", r.Path, r.Error)
		}
		if r.ID != "1" {
			continue
		}
		var names []string
		for _, c := range r.Data.Commands {
			names = append(names, c.Name)
		}
		got := " " + strings.Join(names, " ") + " "
		for _, want := range []string{"mcp", "subagents", "lens-health", "fff-health", "parallel-login", "skill:pi-subagents", "skill:ponytail"} {
			if !strings.Contains(got, " "+want+" ") {
				t.Errorf("/%s is not there: %s", want, got)
			}
		}
		if strings.Contains(stderr.String(), "Failed to load") {
			t.Error(stderr.String())
		}
		return
	}
	t.Fatalf("Pi gave no answer: %s", stderr.String())
}
