package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
)

// fakePiList writes a `pi` that answers --list-models with the given table and records that it ran.
func fakePiList(t *testing.T, table string) (path, ran string) {
	t.Helper()
	dir := t.TempDir()
	ran = filepath.Join(dir, "ran")
	script := "#!/bin/sh\necho x >> " + ran + "\ncat <<'EOF'\n" + table + "EOF\n"
	path = filepath.Join(dir, "pi")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, ran
}

const grokTable = `provider     model     context  max-out  thinking  images
opencode-go  grok-4.7  500K     500K     yes       yes
xai          grok-4.7  500K     500K     yes       yes
`

func TestABareModelIdResolvesToTheSubscription(t *testing.T) {
	pi, _ := fakePiList(t, grokTable)
	for in, want := range map[string]string{
		"grok-4.7":      "xai/grok-4.7",
		"grok-4.7:high": "xai/grok-4.7:high",
		"GROK-4.7":      "xai/GROK-4.7",
	} {
		if got := resolveModel(pi, os.Environ(), in, nil, config.ModelPolicy{}, map[string]string{"xai": "oauth", "opencode-go": "api_key"}); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestTheConfigPolicyDecidesWhenYouWantItDifferently(t *testing.T) {
	pi, _ := fakePiList(t, grokTable)
	pol := config.ModelPolicy{Subscriptions: []string{"opencode-go"}, Fallback: []string{"xai"}}
	if got := resolveModel(pi, os.Environ(), "grok-4.7", nil, pol, map[string]string{"xai": "oauth"}); got != "opencode-go/grok-4.7" {
		t.Errorf("got %q", got)
	}
}

func TestAnExplicitProviderIsNeverTouchedAndNothingIsAsked(t *testing.T) {
	pi, ran := fakePiList(t, grokTable)
	for _, c := range []struct {
		spec string
		pass []string
	}{
		{"opencode-go/grok-4.7", nil},
		{"grok-4.7", []string{"--provider", "opencode-go"}},
		{"grok-4.7", []string{"--provider=opencode-go"}},
		{"", nil},
	} {
		if got := resolveModel(pi, os.Environ(), c.spec, c.pass, config.ModelPolicy{}, nil); got != c.spec {
			t.Errorf("%+v → %q", c, got)
		}
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("pi was asked although the provider was already named")
	}
}

func TestWhenThereIsNothingToDecideTheSpecIsLeftToPi(t *testing.T) {
	pi, _ := fakePiList(t, "provider model context\nxai grok-4.6 500K\nxai grok-4.7 500K\nopencode-go grok-4.7x 1\n")
	for _, spec := range []string{"grok-4.7", "nosuch", "grok"} {
		if got := resolveModel(pi, os.Environ(), spec, nil, config.ModelPolicy{}, nil); got != spec {
			t.Errorf("%q → %q: one provider, or none, is Pi's to resolve", spec, got)
		}
	}
	broken := filepath.Join(t.TempDir(), "pi")
	_ = os.WriteFile(broken, []byte("#!/bin/sh\nexit 3\n"), 0o755)
	if got := resolveModel(broken, os.Environ(), "grok-4.7", nil, config.ModelPolicy{}, nil); got != "grok-4.7" {
		t.Errorf("a failing pi must not change the spec: %q", got)
	}
	if got := resolveModel(filepath.Join(t.TempDir(), "absent"), os.Environ(), "grok-4.7", nil, config.ModelPolicy{}, nil); got != "grok-4.7" {
		t.Errorf("a missing pi must not change the spec: %q", got)
	}
}
