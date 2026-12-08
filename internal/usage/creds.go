package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// CredState is what Pi says about a provider's sign-in.
type CredState int

const (
	// CredNone: Pi holds no credential for the provider (`not_ready`).
	CredNone CredState = iota
	// CredReady: a usable credential.
	CredReady
	// CredExpired: Pi holds one but could not make it usable, for instance a refresh that failed (`invalid`).
	CredExpired
)

// ErrAsk is every failure to get an answer from `pi auth` (it did not start, printed nothing
// sensible, or was killed). It never carries what Pi printed.
var ErrAsk = &Error{"could not ask Pi for the sign-in"}

// PiAuth gets credentials by running `pi auth`, which resolves them the way Pi does (and
// refreshes an expired sign-in under Pi's own file lock). creampi never reads auth.json.
type PiAuth struct {
	// Path is the pi binary, the same one the running Pi uses.
	Path string
	// Env is the environment `pi` runs in: creampi's own, which carries the profile. The bridge's
	// socket and token are removed from it here, whatever the caller passed.
	Env []string
	// Dir is the folder to run in (project settings can matter).
	Dir     string
	Timeout time.Duration
	// Log, when set, hears which provider was asked, what came back and how long it took.
	Log func(format string, args ...any)
}

func (p PiAuth) timeout() time.Duration {
	if p.Timeout > 0 {
		return p.Timeout
	}
	return Timeout
}

// maxOut bounds what is read from `pi auth`: a JWT credential is under 2 KiB.
const maxOut = 256 << 10

type capWriter struct {
	buf bytes.Buffer
	n   int
}

func (w *capWriter) Write(b []byte) (int, error) {
	if room := w.n - w.buf.Len(); room > 0 {
		w.buf.Write(b[:min(len(b), room)])
	}
	return len(b), nil // never fail the child: it would be killed with a broken pipe
}

type authAnswer struct {
	Status      string `json:"status"`
	Credentials string `json:"credentials"`
}

// run asks `pi auth check` about one provider.
func (p PiAuth) run(ctx context.Context, id string, withCredentials bool) (authAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, p.timeout())
	defer cancel()
	args := []string{"auth", "check", "--provider", id, "--json"}
	if withCredentials {
		args = append(args, "--credentials")
	}
	cmd := exec.CommandContext(ctx, p.Path, args...)
	cmd.Dir = p.Dir
	cmd.Env = withoutBridge(p.Env)
	cmd.WaitDelay = 300 * time.Millisecond
	out := &capWriter{n: maxOut}
	cmd.Stdout = out
	// stderr is dropped: it is a message for a person, and nothing here may repeat it
	start := time.Now()
	err := cmd.Run()
	took := time.Since(start).Round(time.Millisecond)

	var ans authAnswer
	var ee *exec.ExitError
	switch {
	case ctx.Err() != nil:
		p.log("usage: asked %s: timed out after %s", id, took)
		return ans, ErrTimeout
	case err != nil && !errors.As(err, &ee):
		p.log("usage: asked %s: pi did not start (%s)", id, took)
		return ans, ErrAsk
	}
	// exit 1 and 2 are answers (`not_ready`, `invalid`) and still print JSON
	if json.Unmarshal(out.buf.Bytes(), &ans) != nil || ans.Status == "" {
		p.log("usage: asked %s: unreadable answer (%s)", id, took)
		return authAnswer{}, ErrAsk
	}
	p.log("usage: asked %s: %s in %s", id, ans.Status, took)
	return ans, nil
}

func (p PiAuth) log(format string, args ...any) {
	if p.Log != nil {
		p.Log(format, args...)
	}
}

func state(status string) CredState {
	switch status {
	case "ready":
		return CredReady
	case "invalid":
		return CredExpired
	}
	return CredNone
}

// Status says whether Pi holds a usable sign-in for the provider, without fetching the secret.
func (p PiAuth) Status(ctx context.Context, id string) (CredState, error) {
	ans, err := p.run(ctx, id, false)
	if err != nil {
		return CredNone, err
	}
	return state(ans.Status), nil
}

// Credential returns the provider's bearer token or API key when it is ready. The string lives in
// the caller's memory for one request.
func (p PiAuth) Credential(ctx context.Context, id string) (string, CredState, error) {
	ans, err := p.run(ctx, id, true)
	if err != nil {
		return "", CredNone, err
	}
	st := state(ans.Status)
	if st == CredReady && ans.Credentials == "" {
		return "", CredNone, ErrAsk
	}
	if st != CredReady {
		return "", st, nil
	}
	return ans.Credentials, st, nil
}

// withoutBridge drops creampi's bridge socket and token, which no child of creampi but Pi's
// own extension may hold.
func withoutBridge(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "CREAMPI_SOCK=") || strings.HasPrefix(kv, "CREAMPI_TOKEN=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// Result is one provider's outcome.
type Result struct {
	Report Report
	// State is what Pi said. With CredNone the provider has no entry at all.
	State CredState
	Err   error
}

// Loader finds out for each provider whether the user is signed in, and reads its usage.
type Loader struct {
	Auth PiAuth
}

// Load asks about a provider that has a reader.
func (l Loader) Load(ctx context.Context, r Reader) Result {
	cred, st, err := l.Auth.Credential(ctx, r.ID())
	switch {
	case err != nil:
		return Result{Err: err, State: CredReady}
	case st == CredNone:
		return Result{State: CredNone}
	case st == CredExpired:
		return Result{State: CredExpired, Err: ErrExpired}
	}
	rep, err := r.Read(ctx, cred)
	cred = "" // the secret is not kept
	if err != nil {
		return Result{State: CredReady, Err: err}
	}
	rep.At = timeNow()
	return Result{Report: rep, State: CredReady}
}

// LoadUnsupported asks only whether the user holds a sign-in for a provider that has no reader.
func (l Loader) LoadUnsupported(ctx context.Context, u Unsupported) Result {
	st, err := l.Auth.Status(ctx, u.PiID)
	switch {
	case err != nil:
		return Result{Err: err, State: CredReady}
	case st == CredNone:
		return Result{State: CredNone}
	}
	rep := u.Entry()
	rep.At = timeNow()
	return Result{Report: rep, State: st}
}
