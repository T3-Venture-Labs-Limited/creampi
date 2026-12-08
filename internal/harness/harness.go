package harness

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Env is one hermetic Pi environment.
type Env struct {
	Root      string // everything lives under here
	Home      string
	AgentDir  string
	MemoryDir string
	WorkDir   string // default cwd for Pi
	Fake      *FakeLLM

	t   testing.TB
	env []string
}

// Option customises New.
type Option func(*Env)

// Settings merges extra keys into the agent's settings.json.
func Settings(extra map[string]any) Option {
	return func(e *Env) {
		p := filepath.Join(e.AgentDir, "settings.json")
		var cur map[string]any
		b, _ := os.ReadFile(p)
		_ = json.Unmarshal(b, &cur)
		for k, v := range extra {
			cur[k] = v
		}
		out, _ := json.MarshalIndent(cur, "", "  ")
		must(e.t, os.WriteFile(p, out, 0o600))
	}
}

// New creates the temp tree, starts the fake model and writes the agent
// config. Cleanup is registered on t.
func New(t testing.TB, opts ...Option) *Env {
	t.Helper()
	root, err := os.MkdirTemp(scratchBase(), "creampi-h-")
	must(t, err)
	e := &Env{t: t, Root: root}
	t.Cleanup(func() { os.RemoveAll(root) })
	e.Home = mk(t, root, "home")
	e.AgentDir = mk(t, root, "agent")
	e.MemoryDir = mk(t, root, "memory")
	e.WorkDir = mk(t, root, "work")
	for _, d := range []string{"config", "state", "cache", "run"} {
		mk(t, root, d)
	}
	_ = os.Chmod(filepath.Join(root, "run"), 0o700)

	e.Fake = NewFakeLLM()
	t.Cleanup(e.Fake.Close)

	models := map[string]any{"providers": map[string]any{"fake": map[string]any{
		"baseUrl": e.Fake.URL(), "api": "openai-completions", "apiKey": "fake",
		"models": []map[string]any{{"id": "fake-1", "name": "fake-1", "contextWindow": 200000, "maxTokens": 1000}},
	}}}
	writeJSON(t, filepath.Join(e.AgentDir, "models.json"), models)
	writeJSON(t, filepath.Join(e.AgentDir, "settings.json"), map[string]any{
		"defaultProvider": "fake", "defaultModel": "fake-1",
	})
	for _, o := range opts {
		o(e)
	}
	e.env = e.buildEnv()
	return e
}

// Environ is the complete environment for a child process: the parent's PATH,
// TERM and locale only, plus the temp directories. ORCA_*, PI_*, CREAMPI_* and
// XDG_* from the parent are never passed through.
func (e *Env) Environ() []string { return append([]string(nil), e.env...) }

func (e *Env) buildEnv() []string {
	keep := map[string]bool{"PATH": true, "TERM": true, "LANG": true, "LC_ALL": true, "TZ": true}
	var out []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if keep[k] {
			out = append(out, kv)
		}
	}
	return append(out,
		"HOME="+e.Home,
		"XDG_CONFIG_HOME="+filepath.Join(e.Root, "config"),
		"XDG_STATE_HOME="+filepath.Join(e.Root, "state"),
		"XDG_CACHE_HOME="+filepath.Join(e.Root, "cache"),
		"XDG_RUNTIME_DIR="+filepath.Join(e.Root, "run"),
		"TMPDIR="+e.Root,
		"PI_CODING_AGENT_DIR="+e.AgentDir,
		"PI_MEMORY_DIR="+e.MemoryDir,
		"PI_OFFLINE=1",
	)
}

// PiArgs are the arguments every harness-run Pi gets by default.
func PiArgs(extra ...string) []string {
	return append([]string{"--mode", "rpc", "--no-skills", "--provider", "fake", "--model", "fake-1"}, extra...)
}

// PiPath finds the pi binary or skips the test.
func PiPath(t testing.TB) string {
	t.Helper()
	p, err := exec.LookPath("pi")
	if err != nil {
		t.Skip("pi not on PATH")
	}
	return p
}

func scratchBase() string {
	if d := os.Getenv("CREAMPI_TEST_TMP"); d != "" {
		return d
	}
	// Default: a short private folder under /tmp, so no developer's home layout matters and unix
	// socket paths stay under macOS's limit of about 104 bytes (os.TempDir() there is much longer).
	base := "/tmp"
	if st, err := os.Stat(base); err != nil || !st.IsDir() {
		base = os.TempDir()
	}
	d := filepath.Join(base, "ct-"+strconv.Itoa(os.Getuid()))
	_ = os.MkdirAll(d, 0o700)
	// canonical: on macOS /tmp is a link to /private/tmp, and Pi reports real paths
	if r, err := filepath.EvalSymlinks(d); err == nil {
		d = r
	}
	return d
}

// InstalledPackage is where the Pi package <name> is installed for the developer running the
// tests: under CREAMPI_TEST_PKGS when that is set, else in the default Pi profile
// (~/.pi/agent/npm/node_modules). It is "" when the package is not there, and tests that need
// the real package skip on that.
func InstalledPackage(name string) string {
	root := os.Getenv("CREAMPI_TEST_PKGS")
	if root == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		root = filepath.Join(h, ".pi", "agent", "npm", "node_modules")
	}
	p := filepath.Join(root, name)
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		return ""
	}
	return p
}

func mk(t testing.TB, root, name string) string {
	t.Helper()
	p := filepath.Join(root, name)
	must(t, os.MkdirAll(p, 0o700))
	return p
}

func writeJSON(t testing.TB, p string, v any) {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	must(t, err)
	must(t, os.WriteFile(p, b, 0o600))
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// TimingBudgetsEnforced says whether a test that checks a time budget should fail when it is
// exceeded. A shared CI runner is several times slower than a developer machine, so there (CI is
// set) the numbers are only logged.
func TimingBudgetsEnforced() bool { return os.Getenv("CI") == "" }

// UseCanonicalTempDir makes the process's temp folder a path with no symbolic links in it, for a
// package's TestMain. On macOS os.TempDir() is under /var, a link to /private/var, and git and Pi
// report the real path, so a test that compares them with t.TempDir() would otherwise differ.
func UseCanonicalTempDir() {
	if r, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		_ = os.Setenv("TMPDIR", r)
	}
}
