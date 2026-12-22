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
	return Defaults(home, exe, filepath.Join(home, ".local", "bin")+":/usr/bin"), home
}

func TestInstallCopiesTheBinaryAndIsIdempotent(t *testing.T) {
	o, home := setup(t)
	r, err := Run(o)
	if err != nil || !r.BinaryChanged || !r.OnPath {
		t.Fatalf("%+v %v", r, err)
	}
	st, err := os.Stat(filepath.Join(home, ".local", "bin", "creampi"))
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("binary %v %v", st, err)
	}
	again, err := Run(o)
	if err != nil || again.BinaryChanged {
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
	if err := os.WriteFile(o.Exe, []byte("binary v2"), 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := Run(o)
	if err != nil || !r.BinaryChanged {
		t.Fatalf("%+v %v", r, err)
	}
	ents, _ := os.ReadDir(filepath.Join(home, ".local", "bin"))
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
	// only the program exists under the fake home
	var found []string
	_ = filepath.Walk(home, func(p string, i os.FileInfo, _ error) error {
		if !i.IsDir() {
			found = append(found, strings.TrimPrefix(p, home))
		}
		return nil
	})
	if len(found) != 1 {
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
