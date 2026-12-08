package bridge

import (
	"context"
	"encoding/json"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/extension"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/secrets"
)

type typedValue struct {
	value string
	ok    bool
	asked chan string
}

func (u *typedValue) AskSecret(_ context.Context, name, _ string) (string, secrets.Answer) {
	select {
	case u.asked <- name:
	default:
	}
	if u.ok {
		return u.value, secrets.Saved
	}
	return "", secrets.Declined
}

// secretsRig starts real Pi with the extension and wires the broker the way creampi does.
func secretsRig(t *testing.T, ui secrets.Asker) (*rig, *secrets.Vault, *secrets.Syncer) {
	t.Helper()
	g := start(t, true)
	if _, err := g.srv.WaitHello(ctxT(t, 30*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(g.e.Root, "state", "creampi", "secrets") // as in production: ~/.local/state/creampi/secrets
	v := secrets.NewVault(filepath.Join(dir, "default.env"))
	sy := &secrets.Syncer{V: v, C: g.srv, Base: []string{"USERS_OWN=mine"}, Guard: dir}
	g.srv.Handle("secret.", (&secrets.Broker{V: v, Sync: sy, UI: ui}).Handle)
	if err := sy.Sync(ctxT(t, 10*time.Second)); err != nil {
		t.Fatal(err)
	}
	return g, v, sy
}

func requests(g *rig, from int) string {
	var b strings.Builder
	for _, r := range g.e.Fake.Requests()[from:] {
		b.Write(r)
	}
	return b.String()
}

func TestTheAgentAsksForAMissingSecretAndItsNextCommandHasIt(t *testing.T) {
	const value = "rw-0123456789abcdef"
	ui := &typedValue{value: value, ok: true, asked: make(chan string, 4)}
	g, v, _ := secretsRig(t, ui)
	before := len(g.e.Fake.Requests())
	prompt(t, g, `CALL request_secret {"name":"RAILWAY_TOKEN","reason":"deploy the app"}`)
	if name := <-ui.asked; name != "RAILWAY_TOKEN" {
		t.Fatalf("asked %q", name)
	}
	if !v.Has("RAILWAY_TOKEN") {
		t.Fatal("not saved")
	}
	if got := g.bash(t, "printenv RAILWAY_TOKEN"); got != value {
		t.Fatalf("the process does not have it: %q", got)
	}
	// the answer the model got says set and never the value
	prompt(t, g, `CALL bash {"command":"printenv RAILWAY_TOKEN"}`)
	reqs := requests(g, before)
	if !strings.Contains(reqs, "RAILWAY_TOKEN is now set") {
		t.Errorf("the model was not told it is set")
	}
	if strings.Contains(reqs, value) {
		t.Errorf("the value reached the model")
	}
	if !strings.Contains(reqs, "‹RAILWAY_TOKEN›") {
		t.Errorf("the command's output should show the placeholder")
	}
	// and a user's own !command output stays away from the model too
	_ = g.bash(t, "printenv RAILWAY_TOKEN")
	before = len(g.e.Fake.Requests())
	prompt(t, g, "hello")
	if strings.Contains(requests(g, before), value) {
		t.Errorf("a !command's output reached the model")
	}
}

func TestAskingForWhatIsAlreadySetOrReservedDoesNotAskTheUser(t *testing.T) {
	ui := &typedValue{value: "x", ok: true, asked: make(chan string, 4)}
	g, _, _ := secretsRig(t, ui)
	before := len(g.e.Fake.Requests())
	prompt(t, g, `CALL request_secret {"name":"HOME","reason":"r"}`)
	prompt(t, g, `CALL request_secret {"name":"LD_PRELOAD","reason":"r"}`)
	select {
	case n := <-ui.asked:
		t.Fatalf("the user was asked for %s", n)
	default:
	}
	reqs := requests(g, before)
	if !strings.Contains(reqs, "HOME is already set") || !strings.Contains(reqs, "LD_PRELOAD was declined") {
		t.Errorf("answers: %.600s", reqs)
	}
}

func TestADeclinedRequestSaysSoAndSavesNothing(t *testing.T) {
	ui := &typedValue{ok: false, asked: make(chan string, 4)}
	g, v, _ := secretsRig(t, ui)
	before := len(g.e.Fake.Requests())
	prompt(t, g, `CALL request_secret {"name":"OPENAI_API_KEY","reason":"r"}`)
	if v.Has("OPENAI_API_KEY") {
		t.Error("saved")
	}
	if !strings.Contains(requests(g, before), "OPENAI_API_KEY was declined by the user") {
		t.Error("the model was not told")
	}
	if got := g.bash(t, "printenv OPENAI_API_KEY || echo none"); got != "none" {
		t.Errorf("%q", got)
	}
}

func TestRemovingASecretGivesTheUsersOwnValueBackOrUnsetsIt(t *testing.T) {
	g, v, sy := secretsRig(t, &typedValue{})
	file := v.Path
	put := func(text string) {
		t.Helper()
		if _, err := secrets.Ensure(file); err != nil {
			t.Fatal(err)
		}
		if err := writeFile(file, text); err != nil {
			t.Fatal(err)
		}
		if _, _, err := v.Reload(); err != nil {
			t.Fatal(err)
		}
		if err := sy.Sync(ctxT(t, 10*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	// the user's own value is "mine" in the base environment; the extension has it from before only if Pi had it,
	// so start Pi's copy as the user's own
	g.bash(t, "true")
	put("USERS_OWN=shadowed\nONLY_TOKEN=gone-soon-123\n")
	if got := g.bash(t, "echo $USERS_OWN $ONLY_TOKEN"); got != "shadowed gone-soon-123" {
		t.Fatalf("with the secrets: %q", got)
	}
	put("# both removed\n")
	if got := g.bash(t, "echo [$USERS_OWN] [$ONLY_TOKEN]"); got != "[mine] []" {
		t.Fatalf("after removal the user's own value is back and the other is gone: %q", got)
	}
}

func TestTheAgentsFileToolsCannotReadTheSecretsFolder(t *testing.T) {
	g, v, _ := secretsRig(t, &typedValue{})
	if err := v.Put("SOME_TOKEN", "value-value-123"); err != nil {
		t.Fatal(err)
	}
	before := len(g.e.Fake.Requests())
	prompt(t, g, `CALL read {"path":"`+v.Path+`"}`)
	prompt(t, g, `CALL bash {"command":"cat `+v.Path+`"}`)
	reqs := requests(g, before)
	if strings.Contains(reqs, "value-value-123") {
		t.Errorf("the file's content reached the model")
	}
	if strings.Count(reqs, "The secrets folder is private") < 2 {
		t.Errorf("both calls should be blocked: %.800s", reqs)
	}
}

func TestWithoutCreampiConnectedTheToolAnswersUnavailable(t *testing.T) {
	g := start(t, true)
	if _, err := g.srv.WaitHello(ctxT(t, 30*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	before := len(g.e.Fake.Requests())
	prompt(t, g, `CALL request_secret {"name":"SOME_TOKEN","reason":"r"}`) // no handler registered: creampi refuses
	if !strings.Contains(requests(g, before), "cannot be requested in this session") {
		t.Errorf("%.500s", requests(g, before))
	}
}

func writeFile(path, text string) error { return os.WriteFile(path, []byte(text), 0o600) }

func sessionFileText(t *testing.T, g *rig) string {
	t.Helper()
	time.Sleep(300 * time.Millisecond)
	b, err := os.ReadFile(g.r.SessionFile())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAToolResultIsKeptOutOfTheSessionFileToo(t *testing.T) {
	const value = "rw-0123456789abcdef"
	g, v, _ := secretsRig(t, &typedValue{})
	if err := v.Put("RAILWAY_TOKEN", value); err != nil {
		t.Fatal(err)
	}
	secretsSync(t, g, v)
	prompt(t, g, `CALL bash {"command":"printenv RAILWAY_TOKEN"}`)
	if text := sessionFileText(t, g); strings.Contains(text, value) {
		t.Errorf("the value is in the session file")
	} else if !strings.Contains(text, "‹RAILWAY_TOKEN›") {
		t.Errorf("no placeholder in the session file")
	}
}

func secretsSync(t *testing.T, g *rig, v *secrets.Vault) {
	t.Helper()
	sy := &secrets.Syncer{V: v, C: g.srv, Guard: filepath.Dir(v.Path)}
	if err := sy.Sync(ctxT(t, 10*time.Second)); err != nil {
		t.Fatal(err)
	}
}

func TestGuardCatchesPathsBuiltALittleDifferentlyAndEveryToolsInput(t *testing.T) {
	g, v, _ := secretsRig(t, &typedValue{})
	if err := v.Put("SOME_TOKEN", "value-value-123"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(v.Path)
	before := len(g.e.Fake.Requests())
	for _, cmd := range []string{
		`cat ` + strings.Replace(dir, "/state/", "/state/./", 1) + `/default.env`,
		`cat "` + filepath.Dir(dir) + `/secrets"/default.env`,
		`cat ` + strings.ReplaceAll(dir, "/", "//") + `/default.env`,
		`cd ` + filepath.Dir(dir) + ` && cat sec*/default.env`, // names the creampi folder
	} {
		prompt(t, g, `CALL bash {"command":`+jsonString(cmd)+`}`)
	}
	prompt(t, g, `CALL read {"path":`+jsonString(v.Path)+`}`)
	prompt(t, g, `CALL grep {"pattern":"TOKEN","path":`+jsonString(dir)+`}`)
	reqs := requests(g, before)
	if strings.Contains(reqs, "value-value-123") {
		t.Errorf("the file's content reached the model")
	}
	if n := strings.Count(reqs, "The secrets folder is private"); n < 6 {
		t.Errorf("%d of 6 calls were blocked", n)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestAShellNoticeCarryingASecretIsRedactedBeforeItReachesTheModel(t *testing.T) {
	const value = "rw-0123456789abcdef"
	g, v, _ := secretsRig(t, &typedValue{})
	if err := v.Put("RAILWAY_TOKEN", value); err != nil {
		t.Fatal(err)
	}
	secretsSync(t, g, v)
	before := len(g.e.Fake.Requests())
	if _, err := g.srv.Call(ctxT(t, 10*time.Second), "shell.notify", map[string]any{"text": "the session printed " + value}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, g.r, "agent_settled")
	reqs := requests(g, before)
	if strings.Contains(reqs, value) {
		t.Errorf("the notice reached the model with the value")
	}
	if !strings.Contains(reqs, "the session printed ‹RAILWAY_TOKEN›") {
		t.Errorf("the notice did not arrive redacted: %.600s", reqs)
	}
	if strings.Contains(sessionFileText(t, g), value) {
		t.Errorf("the notice is in the session file with the value")
	}
}

func TestTwoRequestsInOneMessageAskOneAndAnswerTheOtherBusy(t *testing.T) {
	release := make(chan struct{})
	ui := &blockingAsker{release: release, asked: make(chan string, 4)}
	g, _, _ := secretsRig(t, ui)
	before := len(g.e.Fake.Requests())
	if _, err := g.r.Client().Call(t.Context(), map[string]any{"type": "prompt",
		"message": `CALL request_secret {"name":"FIRST_TOKEN","reason":"r"};;request_secret {"name":"SECOND_TOKEN","reason":"r"}`}); err != nil {
		t.Fatal(err)
	}
	<-ui.asked
	time.Sleep(300 * time.Millisecond) // the second call has been answered by now
	close(release)
	waitFor(t, g.r, "agent_settled")
	reqs := requests(g, before)
	if n := strings.Count(reqs, "was not asked: another secret request is open"); n != 1 {
		t.Errorf("busy answers: %d\n%.800s", n, reqs)
	}
	select {
	case n := <-ui.asked:
		t.Errorf("the user was asked twice: %s", n)
	default:
	}
}

type blockingAsker struct {
	release chan struct{}
	asked   chan string
}

func (b *blockingAsker) AskSecret(ctx context.Context, name, _ string) (string, secrets.Answer) {
	b.asked <- name
	select {
	case <-b.release:
		return "typed-value-12345", secrets.Saved
	case <-ctx.Done():
		return "", secrets.Declined
	}
}

// A user's own !command output is in the session. When the session is compacted it is sent to the model that
// writes the summary: the extension rewrites what is to be summarised first.
func TestACompactionSummaryRequestDoesNotCarryAUsersBashOutput(t *testing.T) {
	const value = "rw-0123456789abcdef"
	g := startWith(t, []harness.Option{harness.Settings(map[string]any{"compaction": map[string]any{"keepRecentTokens": 200, "reserveTokens": 1000}})}, true)
	if _, err := g.srv.WaitHello(ctxT(t, 30*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(g.e.Root, "state", "creampi", "secrets")
	v := secrets.NewVault(filepath.Join(dir, "default.env"))
	if err := v.Put("RAILWAY_TOKEN", value); err != nil {
		t.Fatal(err)
	}
	secretsSync(t, g, v)
	if got := g.bash(t, "printenv RAILWAY_TOKEN"); got != value {
		t.Fatalf("setup: %q", got)
	}
	filler := strings.Repeat("padding so the session is big enough to compact. ", 120)
	for i := 0; i < 8; i++ {
		prompt(t, g, "message "+strings.Repeat("x", i)+" "+filler)
	}
	before := len(g.e.Fake.Requests())
	if _, err := g.r.Client().Call(t.Context(), map[string]any{"type": "compact"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	reqs := requests(g, before)
	if len(g.e.Fake.Requests()) == before {
		t.Fatal("the compaction made no model request")
	}
	if strings.Contains(reqs, value) {
		t.Errorf("the compaction request carries the value")
	}
}

func TestASecretNobodyAnswersIsATimeoutNotUnavailable(t *testing.T) {
	src := string(extension.Bridge)
	const wait = "const SECRET_WAIT_MS = 10 * 60 * 1000;"
	if !strings.Contains(src, wait) {
		t.Fatal("the bridge's wait moved: update this test")
	}
	bridgeSource = []byte(strings.Replace(src, wait, "const SECRET_WAIT_MS = 1500;", 1))
	t.Cleanup(func() { bridgeSource = extension.Bridge })
	ui := &blockingAsker{release: make(chan struct{}), asked: make(chan string, 1)} // never released: the user is away
	g, _, _ := secretsRig(t, ui)
	before := len(g.e.Fake.Requests())
	prompt(t, g, `CALL request_secret {"name":"SOME_TOKEN","reason":"r"}`)
	<-ui.asked
	reqs := requests(g, before)
	if !strings.Contains(reqs, "SOME_TOKEN was not answered: nobody replied within 10 minutes") {
		t.Errorf("%.600s", reqs)
	}
	if strings.Contains(reqs, "cannot be requested in this session") {
		t.Error("a timeout was reported as unavailable")
	}
}
