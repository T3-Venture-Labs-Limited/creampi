package settings

import (
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// Found in the live run: a skills list full of "!exclude" entries was shown as a
// row of hidden values, so the save preview told the user nothing.
func TestExcludePatternsInResourceListsAreShownButCommandsStayHidden(t *testing.T) {
	list := gjson.Parse(`["!hyperframes-*","-skills/langfuse/SKILL.md","+skills/a/SKILL.md"]`)
	for _, key := range []string{"skills", "extensions", "packages", "enabledModels"} {
		got := DisplayValue(key, list)
		for _, want := range []string{"!hyperframes-*", "-skills/langfuse/SKILL.md", "+skills/a/SKILL.md"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q was hidden: %s", key, want, got)
			}
		}
	}
	// the same entries under a key that is not a pattern list are still hidden (a "!cmd" is a command there)
	if got := DisplayValue("env", gjson.Parse(`["!echo hi"]`)); strings.Contains(got, "echo hi") {
		t.Errorf("a command leaked: %s", got)
	}
	if got := DisplayValue("whatever", gjson.Parse(`["!echo hi"]`)); strings.Contains(got, "echo hi") {
		t.Errorf("a command leaked: %s", got)
	}
	// secrets inside a package entry are still hidden
	pk := gjson.Parse(`[{"source":"npm:x","env":{"K":"v"},"url":"https://u:p@h/x","skills":["!a*"]}]`)
	got := DisplayValue("packages", pk)
	for _, leak := range []string{`"v"`, "u:p@"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q leaked: %s", leak, got)
		}
	}
	if !strings.Contains(got, "!a*") {
		t.Errorf("exclude lost: %s", got)
	}
}
