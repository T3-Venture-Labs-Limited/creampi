package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSavingASettingKeepsKeysThisBuildDoesNotKnow(t *testing.T) {
	p := write(t, `{"theme":"charm","future":{"x":[1,2,3]},"anotherNewKey":"keep me"}`)
	if err := Update(p, func(f *File) { f.Theme = "omarchy" }); err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	b, _ := os.ReadFile(p)
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("the file is not JSON: %v\n%s", err, b)
	}
	if string(doc["future"]) != `{"x":[1,2,3]}` && !strings.Contains(string(doc["future"]), `"x"`) {
		t.Errorf("a key this build does not know was lost or changed: %s", doc["future"])
	}
	if string(doc["anotherNewKey"]) != `"keep me"` {
		t.Errorf("another unknown key: %s", doc["anotherNewKey"])
	}
	if string(doc["theme"]) != `"omarchy"` {
		t.Errorf("the setting was not saved: %s", doc["theme"])
	}
	if Load(p).Theme != "omarchy" {
		t.Error("Load does not read the saved file")
	}
}

func TestAKnownKeyTheChangeClearsIsNotBroughtBack(t *testing.T) {
	p := write(t, `{"extensions":{"keepUI":["a"]},"open":{"urls":"terminal-browser"},"future":1}`)
	if err := Update(p, func(f *File) { f.Extensions = ExtensionsConfig{}; f.Open = OpenConfig{} }); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "keepUI") || strings.Contains(string(b), "terminal-browser") {
		t.Errorf("a cleared setting came back:\n%s", b)
	}
	if !strings.Contains(string(b), `"future"`) {
		t.Errorf("the unknown key was lost:\n%s", b)
	}
}

func TestUpdateOnAMissingOrBrokenFileStillWorks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	if err := Update(p, func(f *File) { f.Theme = "x" }); err != nil || Load(p).Theme != "x" {
		t.Fatalf("a missing file: %v", err)
	}
	q := write(t, `{not json`)
	if err := Update(q, func(f *File) { f.Theme = "y" }); err != nil || Load(q).Theme != "y" {
		t.Fatalf("a broken file: %v", err)
	}
}

func TestTheOpenSettingsDefaultToTheSystemBrowserAndAPaneToTheRight(t *testing.T) {
	var o OpenConfig
	if o.TerminalBrowser() || o.Below() {
		t.Error("the defaults are system and right")
	}
	o = OpenConfig{URLs: "terminal-browser", Split: "down"}
	if !o.TerminalBrowser() || !o.Below() {
		t.Error("the choices are not read")
	}
	p := write(t, `{"open":{"urls":"terminal-browser","split":"down"}}`)
	if got := Load(p).Open; got != o {
		t.Errorf("Load: %+v", got)
	}
}

func TestEveryFieldOfFileHasAJSONKey(t *testing.T) {
	for k := range knownKeys() {
		if k == "" {
			t.Error("an empty key")
		}
	}
	if !knownKeys()["open"] || !knownKeys()["theme"] || !knownKeys()["extensions"] {
		t.Errorf("known keys: %v", knownKeys())
	}
}
