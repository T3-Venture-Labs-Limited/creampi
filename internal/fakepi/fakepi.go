// Package fakepi is a scriptable stand-in for `pi --mode rpc`, used by unit
// tests. A test binary calls MaybeRun from TestMain; when CREAMPI_FAKEPI is
// set the binary behaves as the fake instead of running tests.
//
// The script (JSON in CREAMPI_FAKEPI_SCRIPT) lists records to emit at startup
// and rules that react to commands read from stdin.
package fakepi

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// Rule reacts to a command whose fields match Match (string equality).
type Rule struct {
	Match      map[string]any    `json:"match"`
	NoResponse bool              `json:"no_response,omitempty"` // swallow, never answer
	Success    *bool             `json:"success,omitempty"`     // default true
	Data       json.RawMessage   `json:"data,omitempty"`
	Error      string            `json:"error,omitempty"`
	DelayMs    int               `json:"delay_ms,omitempty"` // before the response
	Before     []json.RawMessage `json:"before,omitempty"`   // emitted before the response
	After      []json.RawMessage `json:"after,omitempty"`    // emitted after the response
	AfterDelay int               `json:"after_delay_ms,omitempty"`
	RawAfter   []string          `json:"raw_after,omitempty"` // non-JSON stdout lines
	Exit       *int              `json:"exit,omitempty"`      // exit instead of answering
}

// Script is the whole behaviour.
type Script struct {
	Startup    []json.RawMessage `json:"startup,omitempty"`
	RawStartup []string          `json:"raw_startup,omitempty"`
	Stderr     string            `json:"stderr,omitempty"`
	Rules      []Rule            `json:"rules"`
	// ExitOnClose makes the fake exit 0 when stdin closes (default behaviour).
	CloseDelayMs int `json:"close_delay_ms,omitempty"`
}

// Env names.
const (
	EnvOn     = "CREAMPI_FAKEPI"
	EnvScript = "CREAMPI_FAKEPI_SCRIPT"
	EnvRecord = "CREAMPI_FAKEPI_RECORD" // file where received commands are appended
)

// MaybeRun runs the fake and exits when CREAMPI_FAKEPI is set.
func MaybeRun() {
	if os.Getenv(EnvOn) == "" {
		return
	}
	var s Script
	if raw := os.Getenv(EnvScript); raw != "" {
		if err := json.Unmarshal([]byte(raw), &s); err != nil {
			fmt.Fprintln(os.Stderr, "fakepi: bad script:", err)
			os.Exit(2)
		}
	}
	os.Exit(run(s, os.Stdin, os.Stdout))
}

func run(s Script, in io.Reader, out io.Writer) int {
	w := bufio.NewWriter(out)
	emit := func(raw json.RawMessage) { w.Write(raw); w.WriteByte('\n'); w.Flush() }
	if s.Stderr != "" {
		fmt.Fprintln(os.Stderr, s.Stderr)
	}
	for _, l := range s.RawStartup {
		fmt.Fprintln(w, l)
		w.Flush()
	}
	for _, r := range s.Startup {
		emit(r)
	}
	var rec *os.File
	if p := os.Getenv(EnvRecord); p != "" {
		rec, _ = os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	}
	rd := bufio.NewReaderSize(in, 1<<20)
	for {
		line, err := rd.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			if rec != nil {
				rec.Write(line)
			}
			var cmd map[string]any
			if json.Unmarshal(line, &cmd) == nil {
				if code, done := handle(s, cmd, emit, w); done {
					return code
				}
			}
		}
		if err != nil {
			time.Sleep(time.Duration(s.CloseDelayMs) * time.Millisecond)
			return 0
		}
	}
}

func matches(m map[string]any, cmd map[string]any) bool {
	for k, v := range m {
		if fmt.Sprint(cmd[k]) != fmt.Sprint(v) {
			return false
		}
	}
	return true
}

func handle(s Script, cmd map[string]any, emit func(json.RawMessage), w *bufio.Writer) (int, bool) {
	for _, r := range s.Rules {
		if !matches(r.Match, cmd) {
			continue
		}
		if r.Exit != nil {
			return *r.Exit, true
		}
		for _, b := range r.Before {
			emit(b)
		}
		if r.DelayMs > 0 {
			time.Sleep(time.Duration(r.DelayMs) * time.Millisecond)
		}
		if !r.NoResponse {
			ok := r.Success == nil || *r.Success
			resp := map[string]any{"type": "response", "command": cmd["type"], "success": ok}
			if id, has := cmd["id"]; has {
				resp["id"] = id
			}
			if len(r.Data) > 0 {
				resp["data"] = r.Data
			}
			if r.Error != "" {
				resp["error"] = r.Error
			}
			b, _ := json.Marshal(resp)
			emit(b)
		}
		if r.AfterDelay > 0 {
			time.Sleep(time.Duration(r.AfterDelay) * time.Millisecond)
		}
		for _, l := range r.RawAfter {
			fmt.Fprintln(w, l)
			w.Flush()
		}
		for _, a := range r.After {
			emit(a)
		}
		return 0, false
	}
	return 0, false
}
