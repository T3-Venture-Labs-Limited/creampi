package settings

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// piDocs finds the settings reference of the installed Pi, or skips: it sits in
// docs/ beside the pi binary.
func piSettingsDoc(t *testing.T) (string, string) {
	t.Helper()
	p, err := exec.LookPath("pi")
	if err != nil {
		t.Skip("pi is not installed")
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	doc := filepath.Join(filepath.Dir(p), "docs", "settings.md")
	b, err := os.ReadFile(doc)
	if err != nil {
		t.Skipf("no settings reference at %s", doc)
	}
	return doc, string(b)
}

var docKeyRe = regexp.MustCompile("(?m)^\\| `([A-Za-z][A-Za-z0-9.]*)` \\|")

// documentedKeys are the keys in the first column of the reference's tables.
func documentedKeys(doc string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range docKeyRe.FindAllStringSubmatch(doc, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// A Pi upgrade that documents a new setting shows up here as a failing test that
// names the key, not as a setting that silently has no row.
func TestEveryKeyInPisSettingsReferenceHasARowOrIsDeliberatelyLeftOut(t *testing.T) {
	doc, text := piSettingsDoc(t)
	keys := documentedKeys(text)
	if len(keys) < 60 {
		t.Fatalf("found only %d documented keys in %s: has the reference changed shape?", len(keys), doc)
	}
	have := map[string]bool{}
	for _, k := range schema {
		have[k.Key] = true
	}
	for _, key := range keys {
		if have[key] {
			continue
		}
		if reason, ok := notShown[key]; ok {
			if strings.TrimSpace(reason) == "" {
				t.Errorf("%s is left out without a reason", key)
			}
			continue
		}
		t.Errorf("Pi documents %q (%s) but internal/settings/schema.go has no row for it: add it to schema, or to notShown with a reason", key, doc)
	}
}

// A key in neither the reference nor Pi's behaviour is a typo that would write a
// setting Pi ignores.
func TestEveryKeyInTheSchemaIsOneThePiReferenceDocuments(t *testing.T) {
	_, text := piSettingsDoc(t)
	doc := map[string]bool{}
	for _, k := range documentedKeys(text) {
		doc[k] = true
	}
	for _, k := range schema {
		if !doc[k.Key] {
			t.Errorf("the schema has %q, which this Pi's settings reference does not document", k.Key)
		}
	}
	for key := range notShown {
		if !doc[key] {
			t.Errorf("notShown has %q, which this Pi's settings reference does not document", key)
		}
	}
}

// The table's own rules, independent of Pi: a row a person can use.
func TestEveryRowHasWhatTheWindowNeeds(t *testing.T) {
	seen := map[string]bool{}
	types := map[string]bool{"bool": true, "enum": true, "int": true, "string": true, "strings": true, "object": true, "array": true, "modelmap": true}
	for _, k := range schema {
		if seen[k.Key] {
			t.Errorf("%s is in the schema twice", k.Key)
		}
		seen[k.Key] = true
		if !types[k.Type] {
			t.Errorf("%s: unknown type %q", k.Key, k.Type)
		}
		if k.Type == "enum" && len(k.Enum) < 2 {
			t.Errorf("%s: an enum needs its choices", k.Key)
		}
		if k.Owner == "" {
			if k.Label == "" || k.Help == "" || k.Section == "" {
				t.Errorf("%s: a generic row needs a label, a help line and a section", k.Key)
			}
			if strings.HasSuffix(strings.TrimSpace(k.Help), "...") {
				t.Errorf("%s: help runs out", k.Key)
			}
			if k.TUIOnly != (k.Section == SecPlain) {
				t.Errorf("%s: the Plain pi only section holds exactly the terminal-only settings", k.Key)
			}
		}
		if k.Type == "int" && k.Max != 0 && k.Max < k.Min {
			t.Errorf("%s: maximum %d is below minimum %d", k.Key, k.Max, k.Min)
		}
		if (k.Type == "object" || k.Type == "modelmap" && k.Key != "modelThinkingLevels") && len(k.Fields) == 0 {
			t.Errorf("%s: it needs its fields", k.Key)
		}
	}
	for key, reason := range notShown {
		if seen[key] {
			t.Errorf("%s is both in the schema and left out (%s)", key, reason)
		}
	}
	// the existing apply classes did not move: these four reach Pi through RPC
	live := map[string]bool{"steeringMode": true, "followUpMode": true, "compaction.enabled": true, "retry.enabled": true}
	for _, k := range schema {
		if live[k.Key] != (k.Apply == ApplyLive) {
			t.Errorf("%s: ApplyLive should be exactly the settings with an RPC command", k.Key)
		}
	}
}
