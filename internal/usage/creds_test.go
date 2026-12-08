package usage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakePi writes a shell script that stands in for `pi`. It records its arguments, its working
// directory and the names of its environment variables, then answers according to its
// provider argument.
func fakePi(t *testing.T, cases string) (path, record string) {
	t.Helper()
	dir := t.TempDir()
	record = filepath.Join(dir, "record")
	script := fmt.Sprintf(`#!/bin/sh
{
  echo "ARGS: $*"
  echo "PWD: $PWD"
  env | sed 's/=.*//' | sort | tr '\n' ' ' | sed 's/^/ENVNAMES: /'; echo
} >> %q
prov=""
while [ $# -gt 0 ]; do [ "$1" = "--provider" ] && prov="$2"; shift; done
case "$prov" in
%s
esac
`, record, cases)
	path = filepath.Join(dir, "pi")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, record
}

const answers = `
ready)   printf '{"status":"ready","provider":"ready","authType":"oauth","credentials":"` + secret + `"}'; exit 0 ;;
nocred)  printf '{"status":"not_ready","provider":"nocred","reason":"credentials_not_configured"}'; exit 1 ;;
dead)    printf '{"status":"invalid","provider":"dead","reason":"invalid_state"}'; exit 2 ;;
empty)   printf '{"status":"ready","provider":"empty","authType":"oauth"}'; exit 0 ;;
garbage) printf 'Error: ` + secret + ` exploded'; exit 3 ;;
slow)    sleep 5 ;;
big)     head -c 3000000 /dev/zero | tr '\0' 'x'; exit 0 ;;
`

func newAuth(t *testing.T, path string, logs *[]string) PiAuth {
	return PiAuth{Path: path, Env: append(os.Environ(), "CREAMPI_SOCK=/run/user/1/creampi.sock", "CREAMPI_TOKEN=tok-"+secret, "PI_CODING_AGENT_DIR=/profile"),
		Dir: t.TempDir(), Timeout: 2 * time.Second,
		Log: func(f string, a ...any) { *logs = append(*logs, fmt.Sprintf(f, a...)) }}
}

func TestPiAuthAsksWithTheRightArgumentsAndHidesTheBridge(t *testing.T) {
	path, record := fakePi(t, answers)
	var logs []string
	a := newAuth(t, path, &logs)
	cred, st, err := a.Credential(context.Background(), "ready")
	if err != nil || st != CredReady || cred != secret {
		t.Fatalf("%q %v %v", cred, st, err)
	}
	rec, _ := os.ReadFile(record)
	text := string(rec)
	if !strings.Contains(text, "ARGS: auth check --provider ready --json --credentials") {
		t.Errorf("arguments:\n%s", text)
	}
	if strings.Contains(text, "CREAMPI_SOCK") || strings.Contains(text, "CREAMPI_TOKEN") {
		t.Errorf("the bridge socket or token reached `pi auth`:\n%s", text)
	}
	if !strings.Contains(text, "PI_CODING_AGENT_DIR") {
		t.Errorf("the profile was not passed on:\n%s", text)
	}
	if !strings.Contains(text, "PWD: "+a.Dir) && !strings.Contains(text, filepath.Base(a.Dir)) {
		t.Errorf("not run in the folder:\n%s", text)
	}
}

func TestPiAuthStatusDoesNotAskForTheSecret(t *testing.T) {
	path, record := fakePi(t, answers)
	var logs []string
	st, err := newAuth(t, path, &logs).Status(context.Background(), "ready")
	if err != nil || st != CredReady {
		t.Fatalf("%v %v", st, err)
	}
	rec, _ := os.ReadFile(record)
	if strings.Contains(string(rec), "--credentials") {
		t.Errorf("Status asked for the credential:\n%s", rec)
	}
}

func TestNotReadyGivesNoEntryAndAnInvalidSignInIsExpired(t *testing.T) {
	path, _ := fakePi(t, answers)
	var logs []string
	a := newAuth(t, path, &logs)
	if c, st, err := a.Credential(context.Background(), "nocred"); err != nil || st != CredNone || c != "" {
		t.Errorf("not ready: %q %v %v", c, st, err)
	}
	if c, st, err := a.Credential(context.Background(), "dead"); err != nil || st != CredExpired || c != "" {
		t.Errorf("invalid: %q %v %v", c, st, err)
	}
	res := Loader{Auth: a}.Load(context.Background(), stubReader{id: "nocred"})
	if res.State != CredNone || res.Err != nil || res.Report.ID != "" {
		t.Errorf("a provider with no sign-in must give no entry: %+v", res)
	}
	res = Loader{Auth: a}.Load(context.Background(), stubReader{id: "dead"})
	if res.Err != ErrExpired || res.State != CredExpired {
		t.Errorf("an invalid sign-in says to sign in again: %+v", res)
	}
}

type stubReader struct {
	id   string
	read func(cred string) (Report, error)
}

func (s stubReader) ID() string      { return s.id }
func (s stubReader) Name() string    { return s.id }
func (s stubReader) Console() string { return "https://example.test" }
func (s stubReader) Read(_ context.Context, cred string) (Report, error) {
	if s.read != nil {
		return s.read(cred)
	}
	return Report{ID: s.id, Name: s.id}, nil
}

func TestTheLoaderHandsTheCredentialToTheReaderOnce(t *testing.T) {
	path, _ := fakePi(t, answers)
	var logs []string
	var got string
	res := Loader{Auth: newAuth(t, path, &logs)}.Load(context.Background(), stubReader{id: "ready", read: func(c string) (Report, error) {
		got = c
		return Report{ID: "ready", Windows: []Window{{Name: "5-hour", Percent: 1, HasPercent: true}}}, nil
	}})
	if got != secret || res.Err != nil || res.Report.At.IsZero() {
		t.Errorf("reader saw %q, result %+v", got, res)
	}
	dump := fmt.Sprintf("%+v", res)
	if strings.Contains(dump, secret) {
		t.Errorf("the result holds the credential: %s", dump)
	}
}

func TestATokenNeverReachesTheLogOrAnError(t *testing.T) {
	path, _ := fakePi(t, answers)
	var logs []string
	a := newAuth(t, path, &logs)
	for _, id := range []string{"ready", "nocred", "dead", "empty", "garbage", "big"} {
		_, _, err := a.Credential(context.Background(), id)
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error holds the credential: %v", id, err)
		}
		res := Loader{Auth: a}.Load(context.Background(), stubReader{id: id})
		if res.Err != nil && strings.Contains(res.Err.Error(), secret) {
			t.Errorf("%s: %v", id, res.Err)
		}
	}
	joined := strings.Join(logs, "\n")
	if strings.Contains(joined, secret) || strings.Contains(joined, "tok-") {
		t.Errorf("the debug log holds a secret:\n%s", joined)
	}
	if !strings.Contains(joined, "asked ready: ready in ") || !strings.Contains(joined, "asked nocred: not_ready in ") {
		t.Errorf("the log should say which providers were asked and how long each took:\n%s", joined)
	}
}

func TestGarbageAndMissingCredentialsAreOneFixedMessage(t *testing.T) {
	path, _ := fakePi(t, answers)
	var logs []string
	a := newAuth(t, path, &logs)
	for _, id := range []string{"garbage", "empty", "big"} {
		_, _, err := a.Credential(context.Background(), id)
		if err != ErrAsk {
			t.Errorf("%s: err = %v, want ErrAsk", id, err)
		}
	}
	missing := a
	missing.Path = filepath.Join(t.TempDir(), "no-such-pi")
	if _, _, err := missing.Credential(context.Background(), "ready"); err != ErrAsk {
		t.Errorf("a pi that does not start: %v", err)
	}
}

func TestASlowPiTimesOutAndDoesNotBlock(t *testing.T) {
	path, _ := fakePi(t, answers)
	var logs []string
	a := newAuth(t, path, &logs)
	a.Timeout = 200 * time.Millisecond
	start := time.Now()
	_, _, err := a.Credential(context.Background(), "slow")
	if err != ErrTimeout || time.Since(start) > 3*time.Second {
		t.Errorf("err = %v after %v", err, time.Since(start))
	}
}

func TestAProviderWithoutAReaderIsOnlyAskedAboutStatus(t *testing.T) {
	path, record := fakePi(t, answers)
	var logs []string
	l := Loader{Auth: newAuth(t, path, &logs)}
	res := l.LoadUnsupported(context.Background(), Unsupported{PiID: "ready", Label: "X", URL: "https://x.test"})
	if res.Report.Note != "usage not available here" || res.State != CredReady || res.Report.At.IsZero() {
		t.Errorf("%+v", res)
	}
	if got := l.LoadUnsupported(context.Background(), Unsupported{PiID: "nocred"}); got.State != CredNone {
		t.Errorf("%+v", got)
	}
	rec, _ := os.ReadFile(record)
	if strings.Contains(string(rec), "--credentials") {
		t.Error("the secret of a provider with no reader must not even be fetched")
	}
}
