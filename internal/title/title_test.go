package title

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestCleanTurnsAModelsReplyIntoATitle(t *testing.T) {
	for in, want := range map[string]string{
		"Fix the login redirect bug":                 "Fix the login redirect bug",
		`"Fix the login redirect bug."`:              "Fix the login redirect bug",
		"Title: Add a usage window":                  "Add a usage window",
		"**Refactor** the `auth` module":             "Refactor the auth module",
		"\n\n  Fix tests  \nSome explanation of why": "Fix tests",
		"# Session title":                            "Session title",
		"Fix the login redirect bug!!!":              "Fix the login redirect bug",
		"  many   spaces\there  ":                    "many spaces here",
		"":                                           "",
		"   \n  ":                                    "",
		`""`:                                         "",
		"Move the session browser's title column to the right of names": "Move the session browsers title column",
	} {
		got := Clean(in)
		if got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
		if ansi.StringWidth(got) > MaxLen {
			t.Errorf("%q is %d wide", got, ansi.StringWidth(got))
		}
	}
}

func TestCleanNeverExceedsTheLimitAndKeepsWholeWords(t *testing.T) {
	long := "Investigate why the continuous integration pipeline keeps failing on the nightly build"
	got := Clean(long)
	if ansi.StringWidth(got) > MaxLen || !strings.HasPrefix(long, got) {
		t.Fatalf("%q", got)
	}
	if next := long[len(got):]; !strings.HasPrefix(next, " ") {
		t.Errorf("%q cuts a word: the rest is %q", got, next)
	}
	wide := Clean(strings.Repeat("世界", 40))
	if ansi.StringWidth(wide) > MaxLen || wide == "" {
		t.Errorf("wide characters: %q is %d columns", wide, ansi.StringWidth(wide))
	}
}

func TestFallbackIsTheFirstSentenceOfThePromptCleanedAndCut(t *testing.T) {
	for in, want := range map[string]string{
		"fix the failing login test. It breaks on CI":      "Fix the failing login test",
		"Why does `go test ./...` hang?\nMore detail here": "Why does go test ./... hang",
		"/diff": "/diff",
		"  \n\n  add a scrollbar to the chat window  ": "Add a scrollbar to the chat",
		"": "",
	} {
		got := Fallback(in)
		if got != want {
			t.Errorf("Fallback(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"I need you to do research on the wallet that borrowed from Aave": "Do research on the wallet",
		"can you look into why login fails":                               "Look into why login fails",
		"please fix the build":                                            "Fix the build",
		"I need you to":                                                   "I need you",
	} {
		if got := Fallback(in); got != want {
			t.Errorf("Fallback(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Fallback(strings.Repeat("word ", 50)); ansi.StringWidth(got) > MaxLen || got == "" {
		t.Errorf("%q", got)
	}
}

func TestThePromptNamesTheLimitsAndTheKind(t *testing.T) {
	p := Prompt(FirstPrompt, "hello")
	for _, want := range []string{"6 words", "40 characters", "opening request", "<text>\nhello\n</text>", "no quotes"} {
		if !strings.Contains(p, want) {
			t.Errorf("%q missing from %q", want, p)
		}
	}
	if !strings.Contains(Prompt(Compaction, "x"), "summary") {
		t.Error("a compaction title is made from the summary")
	}
	if got := Prompt(FirstPrompt, strings.Repeat("x", 5000)); len(got) > 2200 {
		t.Errorf("the input is bounded: %d bytes", len(got))
	}
}

func fakePi(t *testing.T, body string) (path, args string) {
	t.Helper()
	dir := t.TempDir()
	args = filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + args + "\n" + body + "\n"
	path = filepath.Join(dir, "pi")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, args
}

func TestGenerateRunsOnePrintPiWithNoSessionToolsOrExtensions(t *testing.T) {
	pi, argsFile := fakePi(t, `echo '"Fix the login redirect"'`)
	got, err := Generate(context.Background(), Options{PiPath: pi, Env: os.Environ(), Model: "xai/grok-4.7"}, FirstPrompt, "the login page redirects wrongly")
	if err != nil || got != "Fix the login redirect" {
		t.Fatalf("%q %v", got, err)
	}
	b, _ := os.ReadFile(argsFile)
	args := string(b)
	for _, want := range []string{"--print", "--no-session", "-ne", "-nt", "-ns", "-nc", "--no-mcp", "--thinking\noff", "--model\nxai/grok-4.7", "the login page redirects wrongly"} {
		if !strings.Contains(args, want) {
			t.Errorf("%q missing from the arguments:\n%s", want, args)
		}
	}
}

func TestGenerateFailuresAreOneErrorThatNeverCarriesTheModelsText(t *testing.T) {
	for name, body := range map[string]string{
		"exit 1":    "echo 'SECRET detail' >&2; exit 1",
		"empty":     "true",
		"only junk": `echo '""'`,
	} {
		pi, _ := fakePi(t, body)
		_, err := Generate(context.Background(), Options{PiPath: pi, Env: os.Environ()}, FirstPrompt, "x")
		if err != ErrNoTitle {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Generate(context.Background(), Options{PiPath: ""}, FirstPrompt, "x"); err != ErrNoTitle {
		t.Error("no pi")
	}
	pi, _ := fakePi(t, "true")
	if _, err := Generate(context.Background(), Options{PiPath: pi}, FirstPrompt, "   "); err != ErrNoTitle {
		t.Error("nothing to title")
	}
}

func TestAHangingModelIsStoppedAtTheTimeout(t *testing.T) {
	pi, _ := fakePi(t, "sleep 30")
	start := time.Now()
	_, err := Generate(context.Background(), Options{PiPath: pi, Env: os.Environ(), Timeout: 200 * time.Millisecond}, FirstPrompt, "x")
	if err != ErrNoTitle || time.Since(start) > 5*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

func TestGenerateAsksTheRunningPiFirstAndStartsAPiOnlyWhenItCannot(t *testing.T) {
	pi, argsFile := fakePi(t, `echo "From the side Pi"`)
	var asked []string
	ask := func(answer string, err error) func(context.Context, string, string) (string, error) {
		return func(_ context.Context, model, prompt string) (string, error) {
			asked = append(asked, model+"|"+prompt)
			return answer, err
		}
	}
	o := Options{PiPath: pi, Env: os.Environ(), Model: "extfake/ext-1", Ask: ask(`Title: "Fix the login loop."`, nil)}
	if got, err := Generate(context.Background(), o, FirstPrompt, "fix it"); err != nil || got != "Fix the login loop" {
		t.Fatalf("%q %v", got, err)
	}
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "extfake/ext-1|Write a title") {
		t.Fatalf("asked %v", asked)
	}
	if _, err := os.Stat(argsFile); err == nil {
		t.Fatal("a side Pi was started although the running Pi answered")
	}
	o.Ask = ask("", errors.New("model not found"))
	if _, err := Generate(context.Background(), o, FirstPrompt, "fix it"); err != ErrNoTitle {
		t.Fatalf("a failed ask is no title: %v", err)
	}
	if _, err := os.Stat(argsFile); err == nil {
		t.Fatal("a failed ask must not start a side Pi")
	}
	o.Ask = ask("", ErrAskUnavailable)
	if got, err := Generate(context.Background(), o, FirstPrompt, "fix it"); err != nil || got != "From the side Pi" {
		t.Fatalf("fallback: %q %v", got, err)
	}
	b, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(b), "-ne\n") || strings.Contains(string(b), "-e\n") {
		t.Errorf("the side Pi runs without extensions and loads none:\n%s", b)
	}
}
