// Package contracts pins what creampi's panels rely on in two third-party Pi
// extensions: their versions, channel names, widget keys, command names and
// message types. The panels read these names, so a rename would silently empty
// a panel; these tests fail first and say what to re-check. They read the
// installed packages and skip when a package is not installed or is not the pinned version
// (set CREAMPI_STRICT_CONTRACTS=1 to make a different version a failure, as a maintainer
// does when bumping a pin). (Payload
// shapes are pinned by the real-extension tests in internal/bridge and by the
// recordings in testdata/subagents.)
package contracts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

const (
	piLensVersion    = "4.4.8"
	subagentsVersion = "0.73.1"
)

// pkgDir is where the package is installed for the developer running the tests, or a skip.
func pkgDir(t *testing.T, name string) string {
	t.Helper()
	d := harness.InstalledPackage(name)
	if d == "" {
		t.Skipf("%s is not installed", name)
	}
	return d
}

// pinned skips (or, with CREAMPI_STRICT_CONTRACTS=1, fails) when the installed version is not the
// one the panel was verified against, with what to re-check.
func pinned(t *testing.T, what, got, want, recheck string) {
	t.Helper()
	if got == want {
		return
	}
	msg := what + " is " + got + "; creampi's panel was verified against " + want + ". " + recheck
	if os.Getenv("CREAMPI_STRICT_CONTRACTS") != "" {
		t.Fatal(msg)
	}
	t.Skip(msg)
}

func version(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(b, &p)
	return p.Version
}

func read(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustContain(t *testing.T, where, text string, needles ...string) {
	t.Helper()
	for _, n := range needles {
		if !strings.Contains(text, n) {
			t.Errorf("%s no longer contains %s: re-check the panel that reads it", where, n)
		}
	}
}

func TestPiLensContract(t *testing.T) {
	dir := pkgDir(t, "pi-lens")
	pinned(t, "pi-lens", version(t, dir), piLensVersion, "Re-run internal/bridge TestLens*, then update this pin")
	src := read(t, dir, "dist", "index.js")
	mustContain(t, "pi-lens dist/index.js", src,
		// the bus channels the bridge forwards, and their payload versions
		`"pilens:diagnostics"`, `BUS_DIAGNOSTICS_VERSION = 1`,
		`"pilens:files:touched"`, `BUS_FILES_TOUCHED_VERSION = 1`,
		// the payload fields the store reads
		`files: fileEntries`, `seq: seqCounter`, `paths: args.paths.map`,
		// the LSP status key the status line shows
		`"pi-lens-lsp"`,
	)
	for _, cmd := range []string{"lens-health", "lens-map", "lens-tdi", "lens-perf", "lens-tools"} {
		mustContain(t, "pi-lens commands", src, `registerCommand("`+cmd+`"`)
	}
	for _, tool := range []string{"lens_diagnostics", "lsp_navigation", "ast_grep_search", "ast_grep_replace", "ast_grep_outline", "module_report", "read_symbol", "read_enclosing", "symbol_search", "project_report"} {
		mustContain(t, "pi-lens tools", src, `name: "`+tool+`"`)
	}
}

func TestPiSubagentsContract(t *testing.T) {
	dir := pkgDir(t, "pi-subagents")
	pinned(t, "pi-subagents", version(t, dir), subagentsVersion, "Re-run internal/bridge TestSubagent*, re-record testdata/subagents, then update this pin")
	types := read(t, dir, "src", "shared", "types.js")
	mustContain(t, "pi-subagents types.js", types,
		`WIDGET_KEY = "subagent-async"`, // the snapshot widget creampi hides and parses
		`async-subagent-runs`,           // where status.json files live
		`PI_SUBAGENTS_TEMP_ROOT`,        // how the temp root is chosen
	)
	rpc := read(t, dir, "src", "extension", "rpc.js")
	mustContain(t, "pi-subagents rpc.js", rpc,
		`subagents:rpc:v1`,
		`SUBAGENT_RPC_METHODS = ["ping", "status", "manage", "spawn", "steer", "interrupt", "stop", "resume", "cost"]`,
	)
	snap := read(t, dir, "src", "runs", "background", "async-status-snapshot.js")
	mustContain(t, "pi-subagents async-status-snapshot.js", snap, `ASYNC_STATUS_SNAPSHOT_WIDGET_PREFIX = "PI_SUBAGENT_ASYNC_JSON:"`)
	proj := read(t, dir, "src", "runs", "shared", "async-status-projection.js")
	mustContain(t, "pi-subagents async-status-projection.js", proj, `"pi-subagents.async-status-snapshot"`)
	notify := read(t, dir, "src", "runs", "background", "notify.js")
	mustContain(t, "pi-subagents notify.js", notify, `customType: "subagent-notify"`)
	ctl := read(t, dir, "src", "extension", "control-notices.js")
	mustContain(t, "pi-subagents control-notices.js", ctl, `"subagent_control_notice"`)
	prompt := read(t, dir, "src", "runs", "shared", "subagent-prompt-runtime.js")
	mustContain(t, "pi-subagents subagent-prompt-runtime.js", prompt, `"subagent-notify"`, `"subagent_control_notice"`)
}

// The names creampi matches are the same ones in its own code, so a change on
// either side shows up here.
func TestCreampiUsesTheContractedNames(t *testing.T) {
	root := "../.."
	bridge := read(t, root, "extension", "creampi-bridge.ts")
	mustContain(t, "extension/creampi-bridge.ts", bridge,
		`"pilens:diagnostics"`, `"pilens:files:touched"`, `subagents:rpc:v1:request`, `subagents:rpc:v1:reply:`)
	for _, m := range []string{"status", "steer", "stop", "interrupt", "resume"} {
		mustContain(t, "bridge subagent methods", bridge, `"`+m+`"`)
	}
	app := read(t, root, "internal", "ui", "app", "pimsg.go") + read(t, root, "internal", "ui", "app", "subagents.go")
	mustContain(t, "app notices", app, `"subagent-notify"`, `"subagent_supervisor_request"`, `"subagent_control_notice"`, `"subagent_steering_notice"`)
	pkg := read(t, root, "internal", "subagents", "subagents.go")
	mustContain(t, "internal/subagents", pkg, `WidgetKey = "subagent-async"`, `PI_SUBAGENT_ASYNC_JSON:`)
	lens := read(t, root, "internal", "ui", "app", "lens.go")
	mustContain(t, "internal/ui/app/lens.go", lens, `"pi-lens-lsp"`)
}
