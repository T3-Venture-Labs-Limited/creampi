package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorNamesReplacedAndKeptExtensions(t *testing.T) {
	agent := t.TempDir()
	if err := os.MkdirAll(filepath.Join(agent, "extensions"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(agent, "extensions", "orca-agent-status.ts"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(agent, "extensions", "orca-prefill.ts"), nil, 0o644) // the same row: named once
	_ = os.WriteFile(filepath.Join(agent, "extensions", "mine.ts"), nil, 0o644)
	pkg := filepath.Join(agent, "npm", "node_modules", "pi-powerline-footer")
	_ = os.MkdirAll(pkg, 0o755)
	_ = os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"pi-powerline-footer"}`), 0o644)
	_ = os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{"packages":["npm:pi-powerline-footer"]}`), 0o644)

	fs := replacedUIFindings(agent, []string{"orca"})
	if len(fs) != 2 {
		t.Fatalf("%+v", fs)
	}
	if fs[0].Name != "replaced UI" || !strings.HasPrefix(fs[0].Text, "pi-powerline-footer:") || !strings.Contains(fs[0].Text, "keepUI") {
		t.Errorf("%+v", fs[0])
	}
	if fs[1].Name != "kept UI" || !strings.HasPrefix(fs[1].Text, "orca:") {
		t.Errorf("%+v", fs[1])
	}
	if got := replacedUIFindings(t.TempDir(), nil); len(got) != 0 {
		t.Errorf("a plain profile: %+v", got)
	}
}
