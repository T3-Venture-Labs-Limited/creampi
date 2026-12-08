package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A fake `pi` that understands only `pi install SRC`: it lists SRC first in the profile's
// settings.json packages, as the real one adds a package. FAKE_MODE=break also changes "theme",
// FAKE_MODE=fail exits with an error, and every call is logged to $FAKE_LOG.
const fakePi = `#!/bin/sh
echo "$PI_CODING_AGENT_DIR $*" >> "$FAKE_LOG"
[ "$1" = install ] || exit 2
[ "$FAKE_MODE" = fail ] && { echo "npm ERR! boom"; exit 1; }
f="$PI_CODING_AGENT_DIR/settings.json"
mkdir -p "$PI_CODING_AGENT_DIR"
if [ -f "$f" ]; then
  sed 's#"packages":\[#"packages":["'"$2"'",#' "$f" > "$f.tmp" && mv "$f.tmp" "$f"
else
  printf '{"packages":["%s"]}' "$2" > "$f"
fi
[ "$FAKE_MODE" = break ] && { sed 's#dark#light#' "$f" > "$f.tmp" && mv "$f.tmp" "$f"; }
echo "installed $2"
exit 0
`

type extRig struct {
	t         *testing.T
	home, log string
	ctx       extCtx
	out, err  *bytes.Buffer
}

// newExtRig is a home with the default profile (settings with one package) and, with launchers,
// the usual pi-dev and pi-writing profiles beside it.
func newExtRig(t *testing.T, launchers bool) *extRig {
	t.Helper()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	r := &extRig{t: t, home: filepath.Join(root, "home"), log: filepath.Join(root, "pi.log"), out: &bytes.Buffer{}, err: &bytes.Buffer{}}
	real := filepath.Join(root, "realbin")
	put(t, filepath.Join(real, "pi"), fakePi, 0o755)
	pathParts := []string{real, "/usr/bin", "/bin"}
	_ = os.MkdirAll(filepath.Join(r.home, ".pi", "agent"), 0o755)
	put(t, filepath.Join(r.home, ".pi", "agent", "settings.json"), `{"theme":"dark","packages":["npm:existing"]}`, 0o644)
	if launchers {
		bin := filepath.Join(root, "bin")
		for _, n := range []string{"pi-dev", "pi-writing"} {
			_ = os.MkdirAll(filepath.Join(r.home, ".pi", "profiles", n), 0o755)
			put(t, filepath.Join(r.home, ".pi", "profiles", n, "settings.json"), `{"theme":"dark","packages":["npm:existing"]}`, 0o644)
			put(t, filepath.Join(bin, n), "#!/bin/sh\nexport PI_CODING_AGENT_DIR=\"$HOME/.pi/profiles/"+n+"\"\nexec pi \"$@\"\n", 0o755)
		}
		pathParts = append([]string{bin}, pathParts...)
	}
	env := []string{"HOME=" + r.home, "PATH=" + strings.Join(pathParts, ":"), "TERM=xterm", "FAKE_LOG=" + r.log}
	r.ctx = extCtx{
		Home: r.home, Cwd: filepath.Join(root, "project"), Environ: env, In: strings.NewReader(""),
		Out: r.out, Err: r.err, LookPath: func(n string) (string, error) {
			if n == "pi" {
				return filepath.Join(real, "pi"), nil
			}
			return "", errors.New("not found")
		}, Timeout: 30 * time.Second,
	}
	_ = os.MkdirAll(r.ctx.Cwd, 0o755)
	return r
}

func (r *extRig) run(args ...string) error {
	r.t.Helper()
	r.out.Reset()
	r.err.Reset()
	return extensionsMain(r.ctx, args)
}

func (r *extRig) settings(profileDir string) string {
	r.t.Helper()
	b, err := os.ReadFile(filepath.Join(r.home, ".pi", profileDir, "settings.json"))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(b)
}

func (r *extRig) piCalls() []string {
	b, _ := os.ReadFile(r.log)
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func TestListWithOneProfileShowsEveryExtensionAndHowToInstallTheMissingOnes(t *testing.T) {
	r := newExtRig(t, false)
	if err := r.run(); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	for _, want := range []string{"EXTENSION", "default", "subagents", "lens", "memory", "sessions", "openspec", "creampi extensions install subagents lens memory sessions"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "--profile") {
		t.Errorf("with one profile there is nothing to choose:\n%s", out)
	}
	if len(r.piCalls()) != 0 {
		t.Error("listing must not run pi")
	}
}

func TestListShowsAColumnPerProfileAndWhatEachHas(t *testing.T) {
	r := newExtRig(t, true)
	// give pi-dev the memory package, installed on disk
	put(t, filepath.Join(r.home, ".pi", "profiles", "pi-dev", "settings.json"), `{"packages":["npm:pi-memory"]}`, 0o644)
	put(t, filepath.Join(r.home, ".pi", "profiles", "pi-dev", "npm", "node_modules", "pi-memory", "package.json"), `{"name":"pi-memory","version":"0.4.2"}`, 0o644)
	if err := r.run("list"); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	for _, want := range []string{"default", "pi-dev", "pi-writing", "yes 0.4.2", "--profile NAME"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestInstallWithSeveralProfilesAndNoChoiceRefusesAndChangesNothing(t *testing.T) {
	r := newExtRig(t, true)
	before := []string{r.settings("agent"), r.settings("profiles/pi-dev"), r.settings("profiles/pi-writing")}
	err := r.run("install", "lens", "--yes")
	if err == nil || !strings.Contains(err.Error(), "--profile") {
		t.Fatalf("expected a request to choose a profile: %v", err)
	}
	after := []string{r.settings("agent"), r.settings("profiles/pi-dev"), r.settings("profiles/pi-writing")}
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("profile %d changed", i)
		}
	}
	if len(r.piCalls()) != 0 {
		t.Error("pi ran without a chosen profile")
	}
}

func TestInstallIntoOneProfileLeavesTheOthersAlone(t *testing.T) {
	r := newExtRig(t, true)
	others := []string{r.settings("agent"), r.settings("profiles/pi-writing")}
	if err := r.run("install", "lens", "memory", "--profile", "dev", "--yes"); err != nil {
		t.Fatalf("%v\n%s%s", err, r.out, r.err)
	}
	got := r.settings("profiles/pi-dev")
	if !strings.Contains(got, "npm:pi-lens@4.4.8") || !strings.Contains(got, "npm:pi-memory@0.4.2") || !strings.Contains(got, `"npm:existing"`) || !strings.Contains(got, `"theme":"dark"`) {
		t.Fatalf("pi-dev settings: %s", got)
	}
	if r.settings("agent") != others[0] || r.settings("profiles/pi-writing") != others[1] {
		t.Error("a profile that was not chosen was changed")
	}
	calls := r.piCalls()
	if len(calls) != 2 {
		t.Fatalf("pi calls: %v", calls)
	}
	for _, c := range calls {
		if !strings.HasPrefix(c, filepath.Join(r.home, ".pi", "profiles", "pi-dev")+" install npm:pi-") {
			t.Errorf("pi must run with the chosen profile's agent folder: %q", c)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(r.home, ".pi", "profiles", "pi-dev", "settings.json.creampi-backup-*")); len(m) != 1 {
		t.Errorf("one backup expected: %v", m)
	}
	if !strings.Contains(r.out.String(), "Restart creampi") {
		t.Errorf("the next step is not said:\n%s", r.out)
	}
}

func TestFlagsMayComeAfterTheNames(t *testing.T) {
	r := newExtRig(t, true)
	if err := r.run("install", "lens", "--profile", "pi-writing", "--latest", "--yes"); err != nil {
		t.Fatalf("%v\n%s%s", err, r.out, r.err)
	}
	if got := r.settings("profiles/pi-writing"); !strings.Contains(got, `"npm:pi-lens"`) || strings.Contains(got, "pi-lens@") {
		t.Fatalf("--latest should install unpinned: %s", got)
	}
}

func TestDryRunAndAnUnansweredQuestionChangeNothing(t *testing.T) {
	r := newExtRig(t, false)
	before := r.settings("agent")
	if err := r.run("install", "subagents", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.out.String(), "pi install npm:pi-subagents@0.73.1") || !strings.Contains(r.out.String(), "Dry run") {
		t.Errorf("the plan is not shown:\n%s", r.out)
	}
	// not a terminal and no --yes: it cannot ask, so it must not install
	err := r.run("install", "subagents")
	if err == nil || !strings.Contains(err.Error(), "--yes") {
		t.Fatalf("expected a hint about --yes: %v", err)
	}
	if r.settings("agent") != before || len(r.piCalls()) != 0 {
		t.Error("something changed")
	}
}

func TestAnInteractiveAnswerDecides(t *testing.T) {
	r := newExtRig(t, false)
	r.ctx.Interactive = true
	r.ctx.In = strings.NewReader("n\n")
	if err := r.run("install", "memory"); err != nil {
		t.Fatal(err)
	}
	if len(r.piCalls()) != 0 || !strings.Contains(r.out.String(), "Cancelled") {
		t.Fatalf("no should cancel:\n%s", r.out)
	}
	r.ctx.In = strings.NewReader("y\n")
	if err := r.run("install", "memory"); err != nil {
		t.Fatalf("%v\n%s", err, r.out)
	}
	if len(r.piCalls()) != 1 {
		t.Fatalf("yes should install: %v", r.piCalls())
	}
}

func TestInstallPutsTheSettingsBackWhenPiChangesMoreThanThePackages(t *testing.T) {
	r := newExtRig(t, false)
	before := r.settings("agent")
	r.ctx.Environ = append(r.ctx.Environ, "FAKE_MODE=break")
	err := r.run("install", "lens", "--yes")
	if err == nil || !strings.Contains(err.Error(), "put back") {
		t.Fatalf("expected the rollback to be reported: %v", err)
	}
	if r.settings("agent") != before {
		t.Fatalf("settings were not restored: %s", r.settings("agent"))
	}
	if !strings.Contains(r.err.String(), "Backup of the settings from before") {
		t.Errorf("the backup location should be said:\n%s", r.err)
	}
}

func TestAFailingInstallIsReportedAndChangesNothing(t *testing.T) {
	r := newExtRig(t, false)
	before := r.settings("agent")
	r.ctx.Environ = append(r.ctx.Environ, "FAKE_MODE=fail")
	err := r.run("install", "lens", "--yes")
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("%v", err)
	}
	if r.settings("agent") != before {
		t.Error("settings changed")
	}
	if !strings.Contains(r.out.String(), "npm ERR! boom") {
		t.Errorf("pi's own output should be shown:\n%s", r.out)
	}
}

func TestInstallSkipsWhatIsThereAndNamesProgramsWithoutInstallingThem(t *testing.T) {
	r := newExtRig(t, false)
	put(t, filepath.Join(r.home, ".pi", "agent", "settings.json"), `{"packages":["npm:pi-lens"]}`, 0o644)
	put(t, filepath.Join(r.home, ".pi", "agent", "npm", "node_modules", "pi-lens", "package.json"), `{"name":"pi-lens","version":"4.4.8"}`, 0o644)
	if err := r.run("install", "lens", "openspec", "--yes"); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	if !strings.Contains(out, "already installed") || !strings.Contains(out, "npm install -g @fission-ai/openspec") || !strings.Contains(out, "Nothing to install") {
		t.Errorf("unexpected:\n%s", out)
	}
	if len(r.piCalls()) != 0 {
		t.Error("nothing should have run")
	}
}

func TestInstallAllMeansEveryPiPackageButNotThePrograms(t *testing.T) {
	r := newExtRig(t, false)
	if err := r.run("install", "all", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	for _, want := range []string{"pi-subagents", "pi-lens", "pi-memory", "pi-session-manager"} {
		if !strings.Contains(out, want) {
			t.Errorf("all should include %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, "openspec") {
		t.Errorf("all must not try a program:\n%s", out)
	}
}

func TestUnknownNamesAndMissingPiAreExplained(t *testing.T) {
	r := newExtRig(t, false)
	if err := r.run("install", "pi-nonsense", "--yes"); err == nil || !strings.Contains(err.Error(), "pi-nonsense") {
		t.Fatalf("%v", err)
	}
	if err := r.run("install"); err == nil || !strings.Contains(err.Error(), "say what to install") {
		t.Fatalf("%v", err)
	}
	r.ctx.LookPath = func(string) (string, error) { return "", errors.New("no") }
	if err := r.run("install", "lens", "--yes"); err == nil || !strings.Contains(err.Error(), "Pi is not on your PATH") {
		t.Fatalf("%v", err)
	}
	if err := r.run("frobnicate"); err == nil {
		t.Fatal("an unknown subcommand must fail")
	}
}

func TestInfoDescribesTheExtensionAndWhereItIs(t *testing.T) {
	r := newExtRig(t, false)
	if err := r.run("info", "subagents"); err != nil {
		t.Fatal(err)
	}
	out := r.out.String()
	for _, want := range []string{"Subagent fleet", "adds:", "without:", "pi-subagents", "default:"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if err := r.run("info", "nope"); err == nil {
		t.Fatal("an unknown name must fail")
	}
}

func TestTheDefaultProfileCanBeNamedBeforePiHasCreatedIt(t *testing.T) {
	r := newExtRig(t, true)
	if err := os.RemoveAll(filepath.Join(r.home, ".pi", "agent")); err != nil {
		t.Fatal(err)
	}
	if err := r.run("install", "lens", "--profile", "default", "--yes"); err != nil {
		t.Fatalf("%v\n%s%s", err, r.out, r.err)
	}
	if got := r.settings("agent"); !strings.Contains(got, "npm:pi-lens@4.4.8") {
		t.Fatalf("the default profile should have been started with the package: %s", got)
	}
	if err := r.run("install", "lens", "--profile", "nonsense", "--yes"); err == nil {
		t.Fatal("an unknown profile must still be refused")
	}
}

func TestTheShellsOwnProfileIsTheDefaultTarget(t *testing.T) {
	r := newExtRig(t, true)
	dir := filepath.Join(r.home, ".pi", "profiles", "pi-writing")
	r.ctx.Environ = append(r.ctx.Environ, "PI_CODING_AGENT_DIR="+dir)
	if err := r.run("install", "memory", "--yes"); err != nil {
		t.Fatalf("%v\n%s", err, r.out)
	}
	if !strings.Contains(r.settings("profiles/pi-writing"), "pi-memory") {
		t.Error("the profile the shell is in should have been used")
	}
}

func TestTheDoctorHintTargetsTheProfileItChecked(t *testing.T) {
	look := func(string) (string, error) { return "", errors.New("no") }
	home := "/home/u"
	if got := profileArg("work", home, "/anywhere", false); got != " --profile work" {
		t.Errorf("named: %q", got)
	}
	if got := profileArg("", home, home+"/.pi/agent", false); got != " --profile default" {
		t.Errorf("the default profile: %q", got)
	}
	if got := profileArg("", home, "/x/agent", true); got != "" {
		t.Errorf("a shell already in a profile needs no flag: %q", got)
	}
	agent := filepath.Join(t.TempDir(), "agent")
	_ = os.MkdirAll(agent, 0o755)
	var hint string
	for _, f := range optionalFindings(agent, " --profile work", look) {
		if f.Name == "lens" {
			hint = f.Text
		}
	}
	if !strings.Contains(hint, "creampi extensions install lens --profile work") {
		t.Errorf("hint: %q", hint)
	}
}
