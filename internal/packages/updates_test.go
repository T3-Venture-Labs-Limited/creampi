package packages

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeNPM writes an executable "npm" that answers `view <name> version` from a table
// (a name mapped to "fail" exits 1, to "slow" sleeps) and appends every call to a log.
func fakeNPM(t *testing.T, answers map[string]string) (cmd []string, calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.log")
	var sb strings.Builder
	sb.WriteString("#!/bin/sh\necho \"$@\" >> " + log + "\n")
	sb.WriteString("[ \"$1\" = view ] || exit 2\nname=\"$2\"\ncase \"$name\" in\n")
	for name, v := range answers {
		switch v {
		case "fail":
			sb.WriteString("  " + name + ") exit 1 ;;\n")
		case "slow":
			sb.WriteString("  " + name + ") sleep 5; echo 9.9.9 ;;\n")
		default:
			sb.WriteString("  " + name + ") echo " + v + " ;;\n")
		}
	}
	sb.WriteString("  *) exit 1 ;;\nesac\n")
	script := filepath.Join(dir, "npm")
	if err := os.WriteFile(script, []byte(sb.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return []string{script}, func() []string {
		b, _ := os.ReadFile(log)
		var out []string
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			if l != "" {
				out = append(out, l)
			}
		}
		return out
	}
}

func pkg(source, installed string) Pkg {
	return Pkg{Identity: source, Source: source, Version: installed, Installed: installed != ""}
}

func TestNPMNameReadsScopedPlainAndPinnedSources(t *testing.T) {
	for _, tc := range []struct {
		in, name string
		pinned   bool
		ok       bool
	}{
		{"npm:pi-lens", "pi-lens", false, true},
		{"npm:@dietrichgebert/ponytail", "@dietrichgebert/ponytail", false, true},
		{"npm:pi-subagents@0.73.1", "pi-subagents", true, true},
		{"npm:@scope/name@1.2.3", "@scope/name", true, true},
		{"git:github.com/u/r", "", false, false},
		{"/home/me/ext", "", false, false},
		{"../../repos/x", "", false, false},
		{"npm:", "", false, false},
	} {
		name, pinned, ok := NPMName(tc.in)
		if name != tc.name || pinned != tc.pinned || ok != tc.ok {
			t.Errorf("NPMName(%q) = %q %v %v, want %q %v %v", tc.in, name, pinned, ok, tc.name, tc.pinned, tc.ok)
		}
	}
}

func TestNewerFollowsSemanticVersionOrdering(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"5.3.2", "5.3.1", true},
		{"5.3.1", "5.3.1", false},
		{"5.3.0", "5.3.1", false},
		{"5.10.0", "5.9.9", true}, // numbers, not text
		{"6.0.0", "5.99.99", true},
		{"1.0.0", "1.0.0-rc.1", true}, // a release is newer than its prerelease
		{"1.0.0-rc.1", "1.0.0", false},
		{"1.0.0-rc.2", "1.0.0-rc.1", true},
		{"1.0.0-rc.10", "1.0.0-rc.9", true}, // numeric identifiers compare as numbers
		{"1.0.0-beta", "1.0.0-alpha", true},
		{"1.0.0-alpha.1", "1.0.0-alpha", true},
		{"1.0.0+build7", "1.0.0", false}, // build metadata is ignored
		{"v2.0.0", "1.9.9", true},
		{"not-a-version", "1.0.0", false},
		{"1.0.0", "", false},
		{"2.0", "1.0.0", false},
	} {
		if got := Newer(tc.a, tc.b); got != tc.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckUpdatesNewerSameOlderPrereleaseAndWhatIsNotChecked(t *testing.T) {
	npm, calls := fakeNPM(t, map[string]string{
		"newer-pkg": "2.0.0", "same-pkg": "1.0.0", "ahead-pkg": "1.0.0", "rc-pkg": "1.0.0",
		"@scope/scoped": "3.4.5",
	})
	pkgs := []Pkg{
		pkg("npm:newer-pkg", "1.9.0"),
		pkg("npm:same-pkg", "1.0.0"),
		pkg("npm:ahead-pkg", "1.1.0"), // installed is ahead of the registry (a local build)
		pkg("npm:rc-pkg", "1.0.0-rc.1"),
		pkg("npm:@scope/scoped", "3.4.4"),
		pkg("npm:pinned-pkg@0.5.0", "0.5.0"),
		pkg("git:github.com/u/r", "1.0.0"),
		pkg("/home/me/ext", ""),
	}
	res := CheckUpdates(context.Background(), pkgs, UpdateOptions{NPM: npm})
	want := map[string]struct {
		kind   string
		latest string
		newer  bool
	}{
		"npm:newer-pkg":        {"npm", "2.0.0", true},
		"npm:same-pkg":         {"npm", "1.0.0", false},
		"npm:ahead-pkg":        {"npm", "1.0.0", false},
		"npm:rc-pkg":           {"npm", "1.0.0", true},
		"npm:@scope/scoped":    {"npm", "3.4.5", true},
		"npm:pinned-pkg@0.5.0": {"pinned", "", false},
		"git:github.com/u/r":   {"other", "", false},
		"/home/me/ext":         {"other", "", false},
	}
	for id, w := range want {
		got := res[id]
		if got.Kind != w.kind || got.Latest != w.latest || got.Newer != w.newer || got.Err != "" {
			t.Errorf("%s: %+v, want %+v", id, got, w)
		}
	}
	if Count(res) != 3 {
		t.Errorf("3 updates expected, got %d", Count(res))
	}
	for _, c := range calls() { // only reads
		if !strings.HasPrefix(c, "view ") {
			t.Errorf("npm was run with %q: the check must only read", c)
		}
	}
	if n := len(calls()); n != 5 {
		t.Errorf("one call per npm package, not for pinned, git or folders: %d calls %v", n, calls())
	}
}

func TestAFailingPackageKeepsItsInstalledVersionAndSaysWhyWithoutStoppingTheOthers(t *testing.T) {
	npm, _ := fakeNPM(t, map[string]string{"good": "2.0.0", "bad": "fail"})
	res := CheckUpdates(context.Background(), []Pkg{pkg("npm:good", "1.0.0"), pkg("npm:bad", "1.0.0"), pkg("npm:unknown", "1.0.0")}, UpdateOptions{NPM: npm})
	if !res["npm:good"].Newer {
		t.Fatalf("good: %+v", res["npm:good"])
	}
	for _, id := range []string{"npm:bad", "npm:unknown"} {
		if s := res[id]; s.Err == "" || s.Newer || s.Latest != "" || s.Checked() {
			t.Errorf("%s: %+v", id, s)
		}
	}
}

func TestAMissingNpmFailsEveryNpmPackageWithAClearReasonAndNoPanic(t *testing.T) {
	res := CheckUpdates(context.Background(), []Pkg{pkg("npm:a", "1.0.0"), pkg("npm:b", "1.0.0"), pkg("git:x/y", "1.0.0")},
		UpdateOptions{NPM: []string{"definitely-not-an-npm-binary"}})
	for _, id := range []string{"npm:a", "npm:b"} {
		if !strings.Contains(res[id].Err, "was not found") || res[id].Newer {
			t.Errorf("%s: %+v", id, res[id])
		}
	}
	if res["git:x/y"].Kind != "other" {
		t.Errorf("a git package is not asked about: %+v", res["git:x/y"])
	}
}

func TestAnAnswerInTheCacheMakesNoCallUntilItIsOlderThanTheTTLOrForced(t *testing.T) {
	npm, calls := fakeNPM(t, map[string]string{"pkg": "2.0.0"})
	cache := filepath.Join(t.TempDir(), "state", "updates.json")
	now := time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	clock := now
	opt := UpdateOptions{NPM: npm, CacheFile: cache, TTL: 6 * time.Hour, Now: func() time.Time { return clock }}
	pkgs := []Pkg{pkg("npm:pkg", "1.0.0")}

	if r := CheckUpdates(context.Background(), pkgs, opt); !r["npm:pkg"].Newer || len(calls()) != 1 {
		t.Fatalf("first: %+v calls %d", r, len(calls()))
	}
	clock = now.Add(5 * time.Hour) // inside the TTL
	if r := CheckUpdates(context.Background(), pkgs, opt); !r["npm:pkg"].Newer || len(calls()) != 1 {
		t.Fatalf("a cache hit must make no call: %+v calls %d", r, len(calls()))
	}
	// the installed version moving on (after an update) changes the result with no call
	if r := CheckUpdates(context.Background(), []Pkg{pkg("npm:pkg", "2.0.0")}, opt); r["npm:pkg"].Newer || len(calls()) != 1 {
		t.Fatalf("after updating: %+v calls %d", r, len(calls()))
	}
	clock = now.Add(7 * time.Hour) // older than the TTL
	CheckUpdates(context.Background(), pkgs, opt)
	if len(calls()) != 2 {
		t.Fatalf("an old cache must ask again: %d calls", len(calls()))
	}
	opt.Force = true
	CheckUpdates(context.Background(), pkgs, opt)
	if len(calls()) != 3 {
		t.Fatalf("Force ignores the cache: %d calls", len(calls()))
	}
	if st, err := os.Stat(cache); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the cache file should be private: %v %v", st, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(cache), ".updates-*.tmp")); len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
}

func TestAFailedAnswerIsNotCachedSoTheNextCheckTriesAgain(t *testing.T) {
	npm, calls := fakeNPM(t, map[string]string{"flaky": "fail"})
	opt := UpdateOptions{NPM: npm, CacheFile: filepath.Join(t.TempDir(), "u.json"), TTL: time.Hour}
	CheckUpdates(context.Background(), []Pkg{pkg("npm:flaky", "1.0.0")}, opt)
	CheckUpdates(context.Background(), []Pkg{pkg("npm:flaky", "1.0.0")}, opt)
	if len(calls()) != 2 {
		t.Fatalf("a failure must not be remembered: %d calls", len(calls()))
	}
}

func TestASlowRegistryIsCutOffAtTheTimeoutAndTheOthersStillAnswer(t *testing.T) {
	npm, _ := fakeNPM(t, map[string]string{"slow": "slow", "quick": "2.0.0"})
	start := time.Now()
	res := CheckUpdates(context.Background(), []Pkg{pkg("npm:slow", "1.0.0"), pkg("npm:quick", "1.0.0")}, UpdateOptions{NPM: npm, Timeout: 300 * time.Millisecond})
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %s: the timeout did not cut the slow one off", d)
	}
	if !strings.Contains(res["npm:slow"].Err, "in time") || !res["npm:quick"].Newer {
		t.Fatalf("slow %+v quick %+v", res["npm:slow"], res["npm:quick"])
	}
}

func TestAtMostFourNpmProcessesRunAtOnceAndAnEntryNamedTwiceIsAskedOnce(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "npm")
	// each process makes its own marker file, counts the markers, notes the count, removes its marker
	body := strings.Join([]string{
		"#!/bin/sh",
		"touch " + dir + "/run.$$",
		"ls " + dir + "/run.* | wc -l >> " + dir + "/counts",
		"sleep 0.3",
		"rm " + dir + "/run.$$",
		"echo 2.0.0",
		"",
	}, "\n")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	var pkgs []Pkg
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		pkgs = append(pkgs, pkg("npm:"+n, "1.0.0"))
	}
	pkgs = append(pkgs, Pkg{Identity: "npm:a#project", Source: "npm:a", Version: "1.0.0"}) // the same package twice
	res := CheckUpdates(context.Background(), pkgs, UpdateOptions{NPM: []string{script}})
	if Count(res) != 9 {
		t.Fatalf("every entry gets its result, including the duplicate: %d", Count(res))
	}
	b, _ := os.ReadFile(filepath.Join(dir, "counts"))
	peak, runs := 0, 0
	for _, f := range strings.Fields(string(b)) {
		n, _ := strconv.Atoi(f)
		peak = max(peak, n)
		runs++
	}
	if runs != 8 {
		t.Fatalf("eight distinct packages are asked once each, got %d runs", runs)
	}
	if peak > 4 || peak < 2 {
		t.Fatalf("peak concurrency %d, want between 2 and 4", peak)
	}
}
