package pi

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignInKindsAreOnlyProviderAndKind(t *testing.T) {
	dir := t.TempDir()
	auth := `{"Anthropic":{"type":"oauth","access":"SECRET-A","refresh":"SECRET-R","expires":1},
	"deepseek":{"type":"api_key","key":"SECRET-K"},"odd":{"type":"something"},"bad":"x"}`
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
	got := SignInKinds(dir)
	if len(got) != 2 || got["anthropic"] != SignInOAuth || got["deepseek"] != SignInAPIKey {
		t.Fatalf("%v", got)
	}
	if s := fmt.Sprint(got); strings.Contains(s, "SECRET") {
		t.Fatalf("a credential came out: %s", s)
	}
}

func TestSignInKindsWithoutAUsableFileAreEmpty(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct{ dir, body string }{{"", ""}, {dir, ""}, {dir, "not json"}, {dir, `["a"]`}} {
		if c.body != "" {
			_ = os.WriteFile(filepath.Join(dir, "auth.json"), []byte(c.body), 0o600)
		}
		if got := SignInKinds(c.dir); len(got) != 0 {
			t.Errorf("%q: %v", c.body, got)
		}
	}
}
