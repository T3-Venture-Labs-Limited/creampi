package install

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) (Options, string) {
	t.Helper()
	home := t.TempDir()
	exe := filepath.Join(t.TempDir(), "creampi-build")
	if err := os.WriteFile(exe, []byte("binary v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	return Defaults(home, exe, []byte("// bridge v1"), filepath.Join(home, ".local", "bin")+":/usr/bin"), home
}

func TestInstallCopiesBinaryAndExtensionAndIsIdempotent(t *testing.T) {
	o, home := setup(t)
	r, err := Run(o)
	if err != nil || !r.BinaryChanged || !r.BridgeChanged || !r.OnPath {
		t.Fatalf("%+v %v", r, err)
	}
	st, err := os.Stat(filepath.Join(home, ".local", "bin", "creampi"))
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("binary %v %v", st, err)
	}
	if b, _ := os.ReadFile(r.Bridge); string(b) != "// bridge v1" {
		t.Fatalf("bridge %q", b)
	}
	again, err := Run(o)
	if err != nil || again.BinaryChanged || again.BridgeChanged {
		t.Fatalf("second run changed things: %+v %v", again, err)
	}
	if !strings.Contains(again.Report(), "up to date") {
		t.Fatalf("report %q", again.Report())
	}
}

func TestInstallUpdatesChangedFilesAtomically(t *testing.T) {
	o, home := setup(t)
	if _, err := Run(o); err != nil {
		t.Fatal(err)
	}
	o.Bridge = []byte("// bridge v2")
	r, err := Run(o)
	if err != nil || r.BinaryChanged || !r.BridgeChanged {
		t.Fatalf("%+v %v", r, err)
	}
	ents, _ := os.ReadDir(filepath.Join(home, ".local", "share", "creampi"))
	if len(ents) != 1 {
		t.Fatalf("temp files left: %v", ents)
	}
}

func TestInstallSaysWhenBinDirIsNotOnPathAndTouchesNothingElse(t *testing.T) {
	o, home := setup(t)
	o.PathEnv = "/usr/bin"
	r, err := Run(o)
	if err != nil || r.OnPath || !strings.Contains(r.Report(), "not on your PATH") {
		t.Fatalf("%+v %v", r, err)
	}
	// only the two creampi locations exist under the fake home
	var found []string
	_ = filepath.Walk(home, func(p string, i os.FileInfo, _ error) error {
		if !i.IsDir() {
			found = append(found, strings.TrimPrefix(p, home))
		}
		return nil
	})
	if len(found) != 2 {
		t.Fatalf("install wrote %v", found)
	}
	for _, f := range found {
		if strings.Contains(f, ".pi") {
			t.Fatalf("install touched Pi's folder: %s", f)
		}
	}
}

func TestMissingSourceIsAnError(t *testing.T) {
	o, _ := setup(t)
	o.Exe = filepath.Join(t.TempDir(), "gone")
	if _, err := Run(o); err == nil {
		t.Fatal("expected an error")
	}
	o.Exe = ""
	if _, err := Run(o); err == nil {
		t.Fatal("expected an error")
	}
}
