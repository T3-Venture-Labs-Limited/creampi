package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const userDoc = `{
  "zeta": {"b": 1,   "a": 2},
  "defaultThinkingLevel": "low",
	"weird":   [1,   2,3],
  "unknownKey": "keep me",
  "apiKey": "sk-SECRET-VALUE-123"
}
`

func readStr(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEditingOneKeyLeavesEveryOtherByteIdentical(t *testing.T) {
	e, s := newEnv(t, userDoc, ``)
	if err := s.Save([]Edit{{Layer: User, Key: "defaultThinkingLevel", Value: "high"}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	got := readStr(t, filepath.Join(e.agent, "settings.json"))
	want := strings.Replace(userDoc, `"defaultThinkingLevel": "low"`, `"defaultThinkingLevel": "high"`, 1)
	if got != want {
		t.Fatalf("bytes outside the edited key changed:\n--- got\n%s\n--- want\n%s", got, want)
	}
	if v := s.Get("defaultThinkingLevel"); v.String() != "high" || v.Source.Layer != User {
		t.Fatalf("the Set does not show what was written: %+v", v)
	}
}

func TestAddingAKeyOnlyAddsThatKey(t *testing.T) {
	e, s := newEnv(t, userDoc, ``)
	if err := s.Save([]Edit{{Layer: User, Key: "steeringMode", Value: "all"}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	got := readStr(t, filepath.Join(e.agent, "settings.json"))
	if !strings.Contains(got, `"steeringMode":"all"`) && !strings.Contains(got, `"steeringMode": "all"`) {
		t.Fatalf("not added:\n%s", got)
	}
	for _, keep := range []string{`"zeta": {"b": 1,   "a": 2}`, "\t\"weird\":   [1,   2,3]", `"unknownKey": "keep me"`, `"apiKey": "sk-SECRET-VALUE-123"`} {
		if !strings.Contains(got, keep) {
			t.Fatalf("lost or reformatted %q:\n%s", keep, got)
		}
	}
	if strings.Index(got, `"zeta"`) > strings.Index(got, `"unknownKey"`) {
		t.Fatal("key order changed")
	}
}

func TestNestedKeysAndResetRemoveOnlyThatKey(t *testing.T) {
	e, s := newEnv(t, `{"compaction": {"enabled": true, "reserveTokens": 1000}, "other": 1}`, ``)
	if err := s.Save([]Edit{{Layer: User, Key: "compaction.enabled", Value: false}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := readStr(t, filepath.Join(e.agent, "settings.json")); got != `{"compaction": {"enabled": false, "reserveTokens": 1000}, "other": 1}` {
		t.Fatalf("%s", got)
	}
	if err := s.Save([]Edit{{Layer: User, Key: "compaction.enabled", Delete: true}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	got := readStr(t, filepath.Join(e.agent, "settings.json"))
	if strings.Contains(got, "enabled") || !strings.Contains(got, "reserveTokens") || !strings.Contains(got, `"other": 1`) {
		t.Fatalf("reset removed the wrong thing: %s", got)
	}
}

func TestResetRemovesTheKeyInsteadOfWritingTheDefault(t *testing.T) {
	e, s := newEnv(t, `{"steeringMode":"all"}`, `{"steeringMode":"one-at-a-time","keep":1}`)
	if err := s.Save([]Edit{{Layer: Project, Key: "steeringMode", Delete: true}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	got := readStr(t, filepath.Join(e.project, ".pi", "settings.json"))
	if strings.Contains(got, "steeringMode") || !strings.Contains(got, `"keep":1`) {
		t.Fatalf("%s", got)
	}
	if v := s.Get("steeringMode"); v.String() != "all" || v.Source.Layer != User {
		t.Fatalf("the row must show the inherited value: %+v", v)
	}
}

func TestABrokenFileIsRefusedAndLeftUntouched(t *testing.T) {
	broken := "{\n  \"steeringMode\": \"all\",\n  \"x\": ,\n}\n"
	e, s := newEnv(t, broken, ``)
	err := s.Save([]Edit{{Layer: User, Key: "steeringMode", Value: "one-at-a-time"}}, SaveOptions{})
	var pe *ParseError
	if !errors.As(err, &pe) {
		t.Fatalf("want a parse error, got %v", err)
	}
	if pe.Line != 3 || !strings.Contains(pe.Error(), "line 3") {
		t.Fatalf("the error must name the line: %+v", pe)
	}
	if got := readStr(t, filepath.Join(e.agent, "settings.json")); got != broken {
		t.Fatalf("a broken file was changed:\n%s", got)
	}
	if _, perr := s.Preview([]Edit{{Layer: User, Key: "steeringMode", Value: "all"}}); !errors.As(perr, &pe) {
		t.Fatal("a preview of a broken file must fail too")
	}
}

func TestAFileThatBreaksAfterItWasReadIsStillRefused(t *testing.T) {
	e, s := newEnv(t, `{"a":1}`, ``)
	p := filepath.Join(e.agent, "settings.json")
	if err := os.WriteFile(p, []byte(`{"a":`), 0o600); err != nil {
		t.Fatal(err)
	}
	var pe *ParseError
	if err := s.Save([]Edit{{Layer: User, Key: "a", Value: 2}}, SaveOptions{Accept: true}); !errors.As(err, &pe) {
		t.Fatalf("%v", err)
	}
}

func TestChangedOnDiskAsksAgainWithTheCurrentDiskValue(t *testing.T) {
	e, s := newEnv(t, `{"steeringMode":"all"}`, ``)
	p := filepath.Join(e.agent, "settings.json")
	if err := os.WriteFile(p, []byte(`{"steeringMode":"one-at-a-time","added":"by plain pi"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	err := s.Save([]Edit{{Layer: User, Key: "steeringMode", Value: "all"}}, SaveOptions{})
	var ce *ChangedOnDiskError
	if !errors.As(err, &ce) {
		t.Fatalf("want ChangedOnDiskError, got %v", err)
	}
	if len(ce.Changes) != 1 || ce.Changes[0].Old != "one-at-a-time" || ce.Changes[0].New != "all" {
		t.Fatalf("the preview must show the disk value: %+v", ce.Changes)
	}
	if readStr(t, p) != `{"steeringMode":"one-at-a-time","added":"by plain pi"}` {
		t.Fatal("the file was written without confirmation")
	}
	if err := s.Save([]Edit{{Layer: User, Key: "steeringMode", Value: "all"}}, SaveOptions{Accept: true}); err != nil {
		t.Fatal(err)
	}
	got := readStr(t, p)
	if !strings.Contains(got, `"added":"by plain pi"`) || !strings.Contains(got, `"steeringMode":"all"`) {
		t.Fatalf("the other writer's change was lost: %s", got)
	}
}

func TestASymlinkedFileStaysASymlinkAndItsTargetIsUpdated(t *testing.T) {
	agent, project := t.TempDir(), t.TempDir()
	real := filepath.Join(t.TempDir(), "dotfiles", "pi-settings.json")
	put(t, real, `{"steeringMode":"all"}`)
	link := filepath.Join(agent, "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	s := Load(agent, project)
	if err := s.Save([]Edit{{Layer: User, Key: "steeringMode", Value: "one-at-a-time"}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink was replaced by a file: %v %v", fi, err)
	}
	if got := readStr(t, real); got != `{"steeringMode":"one-at-a-time"}` {
		t.Fatalf("target: %s", got)
	}
	leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(real), ".creampi-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temporary files left: %v", leftovers)
	}
}

func TestFileModeIsKeptAndNewFilesArePrivate(t *testing.T) {
	e, s := newEnv(t, `{"a":1}`, ``)
	p := filepath.Join(e.agent, "settings.json")
	if err := os.Chmod(p, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := s.Save([]Edit{{Layer: User, Key: "a", Value: 2}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	// a project file that does not exist yet
	if err := s.Save([]Edit{{Layer: Project, Key: "steeringMode", Value: "all"}}, SaveOptions{}); err != nil {
		t.Fatal(err)
	}
	pp := filepath.Join(e.project, ".pi", "settings.json")
	if fi, err := os.Stat(pp); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("new file: %v %v", fi, err)
	}
	if got := readStr(t, pp); !strings.Contains(got, "\n  \"steeringMode\": \"all\"") {
		t.Fatalf("a new file should read well:\n%s", got)
	}
}

func TestProjectScopeIsRefusedWhenUntrustedOrForAgentDirOnlyKeys(t *testing.T) {
	agent, project := t.TempDir(), t.TempDir()
	put(t, filepath.Join(agent, "settings.json"), `{}`)
	s := Load(agent, project) // untrusted
	if err := s.Save([]Edit{{Layer: Project, Key: "steeringMode", Value: "all"}}, SaveOptions{}); err == nil || !strings.Contains(err.Error(), "not trusted") {
		t.Fatalf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(project, ".pi")); err == nil {
		t.Fatal("a project folder was created for an untrusted project")
	}
	_, s2 := newEnv(t, `{}`, ``)
	for _, key := range []string{"defaultProjectTrust", "httpProxy", "cacheWarming"} {
		if err := s2.Save([]Edit{{Layer: Project, Key: key, Value: "x"}}, SaveOptions{}); err == nil || !strings.Contains(err.Error(), "agent directory") {
			t.Errorf("%s: %v", key, err)
		}
	}
	if err := s2.Save([]Edit{{Layer: Session, Key: "steeringMode", Value: "all"}}, SaveOptions{}); err == nil {
		t.Fatal("a session value must not be saved to a file")
	}
}

func TestAllFilesAreCheckedBeforeAnyIsWritten(t *testing.T) {
	e, s := newEnv(t, `{"a":1}`, `{"b":`) // the project file is broken
	err := s.Save([]Edit{{Layer: User, Key: "a", Value: 2}, {Layer: Project, Key: "steeringMode", Value: "all"}}, SaveOptions{})
	if err == nil {
		t.Fatal("expected a refusal")
	}
	if got := readStr(t, filepath.Join(e.agent, "settings.json")); got != `{"a":1}` {
		t.Fatalf("the good file was written although the other was refused: %s", got)
	}
}

// ---- redaction ----

const secretDoc = `{
  "providers": {"x": {"apiKey": "sk-LIVE-1234567890", "baseUrl": "https://user:p4ss@host.example/v1", "headers": {"Authorization": "Bearer abc.def.ghi", "X-Other": "plain"}}},
  "mcpServers": {"s": {"command": "run", "env": {"TOKEN": "${MY_TOKEN}", "PLAIN": "value"}, "url": "https://example.com/mcp?x=1", "auth": "!cat /secret"}},
  "password": "hunter2",
  "client_secret": "shh",
  "note": "visible text",
  "list": ["${ENV_REF}", "ok"],
  "credentials": {"user": "me", "pass": "pw"}
}`

func TestRedactJSONHidesEverySecretAndKeepsTheRest(t *testing.T) {
	out, err := RedactJSON([]byte(secretDoc))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, secret := range []string{"sk-LIVE-1234567890", "p4ss", "abc.def.ghi", "MY_TOKEN", "hunter2", "shh", "cat /secret", "ENV_REF", `"pw"`, `"plain"`, `"value"`} {
		if strings.Contains(text, secret) {
			t.Errorf("leaked %q in:\n%s", secret, text)
		}
	}
	for _, keep := range []string{"visible text", "https://example.com/mcp?x=1", `"command": "run"`, `"ok"`, Hidden} {
		if !strings.Contains(text, keep) {
			t.Errorf("lost %q in:\n%s", keep, text)
		}
	}
	if _, err := RedactJSON([]byte(`{broken`)); err == nil {
		t.Fatal("invalid JSON must not be shown")
	}
}

func TestPreviewsNeverShowSecretValues(t *testing.T) {
	e, s := newEnv(t, secretDoc, ``)
	_ = e
	edits := []Edit{
		{Layer: User, Key: "password", Value: "new-hunter3"},
		{Layer: User, Key: "providers.x.apiKey", Value: "sk-NEW-0987654321"},
		{Layer: User, Key: "client_secret", Delete: true},
		{Layer: User, Key: "note", Value: "https://u:pw2@h.example/"},
		{Layer: User, Key: "steeringMode", Value: "all"},
	}
	cs, err := s.Preview(edits)
	if err != nil {
		t.Fatal(err)
	}
	text := Describe(cs)
	for _, secret := range []string{"hunter2", "hunter3", "sk-LIVE", "sk-NEW", "shh", "pw2"} {
		if strings.Contains(text, secret) {
			t.Errorf("preview leaked %q:\n%s", secret, text)
		}
	}
	if !strings.Contains(text, "steeringMode") || !strings.Contains(text, "+ all") || !strings.Contains(text, "- (unset)") {
		t.Fatalf("a plain change must show:\n%s", text)
	}
	if strings.Count(text, Hidden) < 4 {
		t.Fatalf("secrets should show as set:\n%s", text)
	}
}

func TestChangedOnDiskPreviewIsRedactedToo(t *testing.T) {
	e, s := newEnv(t, `{"a":1}`, ``)
	p := filepath.Join(e.agent, "settings.json")
	_ = os.WriteFile(p, []byte(`{"a":1,"token":"tok-OTHER-WRITER"}`), 0o600)
	err := s.Save([]Edit{{Layer: User, Key: "token", Value: "tok-MINE"}}, SaveOptions{})
	var ce *ChangedOnDiskError
	if !errors.As(err, &ce) {
		t.Fatal(err)
	}
	if text := Describe(ce.Changes); strings.Contains(text, "tok-") {
		t.Fatalf("leaked:\n%s", text)
	}
}

func TestDisplayValueRules(t *testing.T) {
	_, s := newEnv(t, `{"httpProxy":"http://me:pw@proxy:8080","steeringMode":"all","enabledModels":["a/*","b"]}`, ``)
	if got := DisplayValue("httpProxy", s.Get("httpProxy").Raw); got != Hidden {
		t.Errorf("credentials in a URL: %q", got)
	}
	if got := DisplayValue("steeringMode", s.Get("steeringMode").Raw); got != "all" {
		t.Errorf("%q", got)
	}
	if got := DisplayValue("enabledModels", s.Get("enabledModels").Raw); got != `["a/*","b"]` {
		t.Errorf("%q", got)
	}
	if got := DisplayValue("nope", s.Get("nope").Raw); got != "(unset)" {
		t.Errorf("%q", got)
	}
}
