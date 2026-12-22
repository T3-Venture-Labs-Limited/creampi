package pack

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEveryItemIsInTheLockWithAPinnedVersion(t *testing.T) {
	seen := map[string]bool{}
	for _, it := range Items() {
		if seen[it.ID] || it.ID == "" || it.Title == "" || it.Gives == "" || len(it.entries) == 0 {
			t.Errorf("bad item %+v", it)
		}
		seen[it.ID] = true
		if it.Package != "" && it.Version() == "" {
			t.Errorf("%s: %s is not in the lock file", it.ID, it.Package)
		}
	}
}

func TestEveryPlatformGetsItsPackagesWithChecksums(t *testing.T) {
	for _, p := range [][2]string{{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"}} {
		pkgs, err := forPlatform(p[0], p[1], false)
		if err != nil {
			t.Fatal(err)
		}
		native := 0
		for _, k := range pkgs {
			if !strings.HasPrefix(k.Integrity, "sha512-") || !strings.HasPrefix(k.Resolved, "https://registry.npmjs.org/") {
				t.Errorf("%v: %s has no checksum or comes from elsewhere: %s", p, k.path, k.Resolved)
			}
			if strings.Contains(k.path, "win32") || strings.Contains(k.path, "android") || strings.Contains(k.path, "musl") {
				t.Errorf("%v: %s is for another system", p, k.path)
			}
			if len(k.CPU) == 1 {
				native++
			}
		}
		if native < 3 { // ast-grep, its library and the file search each have a native part
			t.Errorf("%v: only %d native packages", p, native)
		}
		if piReleases[p[0]+"/"+p[1]].asset == "" {
			t.Errorf("%v: no Pi", p)
		}
	}
}

func archive(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	for _, n := range names {
		if err := w.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: 1, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x"))
	}
	_ = w.Close()
	_ = gz.Close()
	return b.Bytes()
}

func TestAnArchiveCannotWriteOutsideItsFolder(t *testing.T) {
	dir := t.TempDir()
	if err := untar(archive(t, "package/a.js", "package/sub/b.js"), filepath.Join(dir, "in"), true); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(dir, "in", "sub", "b.js")) || exists(filepath.Join(dir, "in", "package")) {
		t.Fatal("the first folder is left out")
	}
	for _, bad := range []string{"package/../../out.js", "package//etc/../../../x"} {
		if err := untar(archive(t, bad), filepath.Join(dir, "in"), true); err == nil {
			t.Errorf("%q was unpacked", bad)
		}
	}
	if err := untar(archive(t, "/abs"), filepath.Join(dir, "in"), false); err == nil {
		t.Error("an absolute name was unpacked")
	}
}

func TestADownloadThatDoesNotMatchIsRefusedAndLeavesNothing(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond) // do not wait for the retries
	defer cancel()
	get := func(context.Context, string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(archive(t, "pi/pi"))), nil
	}
	if err := s.Install(ctx, get, nil); err == nil {
		t.Fatal("a wrong download was taken")
	}
	if s.Ready() || exists(s.Pi()) {
		t.Fatal("something was put in place")
	}
	left, _ := filepath.Glob(filepath.Join(s.Dir, "pi", ".partial-*"))
	if len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestAnInterruptedInstallIsStartedAgain(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	dir := filepath.Join(s.Dir, "x")
	if err := s.whole(dir, func(tmp string) error {
		_ = os.WriteFile(filepath.Join(tmp, "half"), nil, 0o644)
		return errors.New("cut")
	}); err == nil || exists(dir) {
		t.Fatal("a half install was put in place")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { // half done by something else
		t.Fatal(err)
	}
	if err := s.whole(dir, func(tmp string) error { return s.writeOwn(tmp) }); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "node_modules/@earendil-works/pi-coding-agent/package.json")); !strings.Contains(string(b), `"version": "`+PiVersion+`"`) {
		t.Fatalf("the stand-in for Pi's package: %s", b)
	}
	if !exists(filepath.Join(dir, doneFile)) || !exists(filepath.Join(dir, "tracing", "src", "index.ts")) || exists(filepath.Join(dir, "pack.json")) {
		t.Fatal("the folder is not whole")
	}
}

func launch(t *testing.T, c Choice, tracing bool, settings string) Launch {
	t.Helper()
	agent := t.TempDir()
	if settings != "" {
		if err := os.WriteFile(filepath.Join(agent, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return Store{Dir: "/data"}.Launch(c, tracing, agent, "/work/app", "/home/me")
}

func has(l Launch, part string) bool {
	return slices.ContainsFunc(l.Args, func(a string) bool { return strings.Contains(a, part) })
}

func TestWhatPiIsStartedWith(t *testing.T) {
	l := launch(t, Choice{}, false, "")
	if l.Args[0] != "--no-extensions" || !has(l, "builtin:mcp") || !has(l, "pi-subagents/index.js") || !has(l, "skills/pi-subagents") {
		t.Fatalf("%v", l.Args)
	}
	for _, not := range []string{"ponytail", "anthropic-auth", "session-recall", "tracing"} {
		if has(l, not) {
			t.Errorf("%s is on without being asked for", not)
		}
	}
	extra := filepath.Join(t.TempDir(), "mine.ts")
	if err := os.WriteFile(extra, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l = launch(t, Choice{On: []string{"ponytail", "claude"}, Off: []string{"lens"}, Extra: []string{extra, "~/gone.ts"}}, true, `{"extensions":["-builtin:llama.cpp"]}`)
	if !has(l, "ponytail") || !has(l, "anthropic-auth") || !has(l, "tracing/src/index.ts") || !has(l, extra) || has(l, "pi-lens") || has(l, "llama") {
		t.Fatalf("%v", l.Args)
	}
	if len(l.Missing) != 1 || l.Missing[0] != "/home/me/gone.ts" {
		t.Fatalf("missing: %v", l.Missing)
	}
}

func TestSubagentsGetTheSearchToolsUnlessTheUserHasAPolicy(t *testing.T) {
	env := func(settings string, c Choice) string { return strings.Join(launch(t, c, false, settings).Env, "\n") }
	if got := env("", Choice{}); !strings.Contains(got, "CREAMPI_CHILD_EXTENSIONS=") || !strings.Contains(got, "pi-fff") {
		t.Fatalf("%s", got)
	}
	for name, s := range map[string]string{"a list": `{"subagents":{"defaultExtensions":[]}}`, "packages": `{"packages":["npm:x"]}`} {
		if got := env(s, Choice{}); strings.Contains(got, "CREAMPI_CHILD") || !strings.Contains(got, "CREAMPI_SUBAGENTS_DIR=") {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := env("", Choice{Off: []string{"subagents"}}); strings.Contains(got, "CREAMPI_CHILD") {
		t.Errorf("without subagents: %s", got)
	}
}

func TestPiLensDataIsKeptPerProject(t *testing.T) {
	s := Store{Dir: "/data"}
	a, b := s.lensData("/work/a"), s.lensData("/work-a")
	if a == b || filepath.Dir(a) != "/data/lens" || a != s.lensData("/work/a") {
		t.Fatalf("%s %s", a, b)
	}
}

func TestEachVersionOfTheCompanionHasItsOwnFile(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	a, err := s.Companion([]byte("// one"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Companion([]byte("// two"))
	if err != nil || a == b {
		t.Fatalf("%s %s %v", a, b, err)
	}
	if again, _ := s.Companion([]byte("// one")); again != a {
		t.Fatalf("%s, then %s", a, again)
	}
	if got, _ := os.ReadFile(a); string(got) != "// one" {
		t.Fatalf("%q", got)
	}
}

func TestPruneKeepsWhatIsUsed(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	old := time.Now().Add(-90 * 24 * time.Hour)
	mk := func(p string, at time.Time) string {
		d := filepath.Join(s.Dir, p)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(d, at, at)
		return d
	}
	gone := []string{mk("pack/0ld", old), mk("pi/0.1.0", old), mk("lens/dead", old)}
	kept := []string{mk("pi/"+PiVersion, old), mk("pack/recent", time.Now()), mk("lens/live", time.Now()), mk("other", old)}
	mkcur := s.ExtDir()
	_ = os.MkdirAll(mkcur, 0o755)
	_ = os.Chtimes(mkcur, old, old)
	s.Prune()
	for _, d := range gone {
		if exists(d) {
			t.Errorf("%s was kept", d)
		}
	}
	for _, d := range append(kept, mkcur) {
		if !exists(d) {
			t.Errorf("%s was removed", d)
		}
	}
}
