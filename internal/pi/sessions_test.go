package pi

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mkSession(t *testing.T, dir, name, id, cwd string) string {
	t.Helper()
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, name)
	os.WriteFile(p, []byte(`{"type":"session","version":3,"id":"`+id+`","timestamp":"2026-10-16T00:00:00Z","cwd":"`+cwd+`"}`+"\n"), 0o644)
	return p
}

func TestEncodeCwd(t *testing.T) {
	if got := EncodeCwd("/home/dev/creampi"); got != "--home-dev-creampi--" {
		t.Error(got)
	}
	if got := EncodeCwd(`C:\x\y`); got != "--C--x-y--" {
		t.Error(got)
	}
}

func TestSessionDirPrecedence(t *testing.T) {
	agent := t.TempDir()
	cwd := "/work/proj"
	def := filepath.Join(agent, "sessions", "--work-proj--")
	if got := SessionDir(SessionDirOpts{AgentDir: agent, Cwd: cwd}); got != def {
		t.Error(got)
	}
	os.WriteFile(filepath.Join(agent, "settings.json"), []byte(`{"sessionDir":"rel/s"}`), 0o644)
	if got := SessionDir(SessionDirOpts{AgentDir: agent, Cwd: cwd}); got != "/work/proj/rel/s" {
		t.Error(got)
	}
	env := []string{"PI_CODING_AGENT_SESSION_DIR=/env/s"}
	if got := SessionDir(SessionDirOpts{AgentDir: agent, Cwd: cwd, Env: env}); got != "/env/s" {
		t.Error(got)
	}
	if got := SessionDir(SessionDirOpts{AgentDir: agent, Cwd: cwd, Env: env, Flag: "/flag/s"}); got != "/flag/s" {
		t.Error(got)
	}
}

func TestResolve(t *testing.T) {
	agent := t.TempDir()
	cwd := "/work/proj"
	dir := SessionDir(SessionDirOpts{AgentDir: agent, Cwd: cwd})
	old := mkSession(t, dir, "2026-10-01T00-00-00-000Z_aaaa1111-0000-0000-0000-000000000000.jsonl", "aaaa1111-0000-0000-0000-000000000000", cwd)
	newer := mkSession(t, dir, "2026-10-02T00-00-00-000Z_bbbb2222-0000-0000-0000-000000000000.jsonl", "bbbb2222-0000-0000-0000-000000000000", cwd)
	other := mkSession(t, filepath.Join(agent, "sessions", "--elsewhere--"), "2026-09-01T00-00-00-000Z_cccc3333-0000-0000-0000-000000000000.jsonl", "cccc3333-0000-0000-0000-000000000000", "/elsewhere")
	base := ResolveOpts{SessionDirOpts: SessionDirOpts{AgentDir: agent, Cwd: cwd}}

	r := base
	r.Continue = true
	if tg, err := Resolve(r); err != nil || tg.File != newer {
		t.Errorf("continue: %+v %v", tg, err)
	}
	r = base
	r.Session = "aaaa"
	if tg, err := Resolve(r); err != nil || tg.File != old {
		t.Errorf("prefix: %+v %v", tg, err)
	}
	r.Session = "cccc3333" // other folder
	if tg, err := Resolve(r); err != nil || tg.File != other {
		t.Errorf("other folder: %+v %v", tg, err)
	}
	r.Session = old // path
	if tg, err := Resolve(r); err != nil || tg.File != old {
		t.Errorf("path: %+v %v", tg, err)
	}
	r.Session = "zzzz"
	if _, err := Resolve(r); err == nil {
		t.Error("expected no match")
	}
	mkSession(t, dir, "2026-10-03T00-00-00-000Z_aaaa9999-0000-0000-0000-000000000000.jsonl", "aaaa9999-0000-0000-0000-000000000000", cwd)
	r.Session = "aaaa"
	if _, err := Resolve(r); !errors.Is(err, ErrAmbiguous) {
		t.Errorf("ambiguous: %v", err)
	}
	// nothing requested, or -c with an empty folder: a new session
	r = base
	r.AgentDir, r.Continue = t.TempDir(), true
	tg, err := Resolve(r)
	if err != nil || !tg.New || len(tg.ID) != 36 || strings.Count(tg.ID, "-") != 4 {
		t.Errorf("new: %+v %v", tg, err)
	}
}

func TestReadHeader(t *testing.T) {
	d := t.TempDir()
	p := mkSession(t, d, "x.jsonl", "id1", "/some/where")
	h, err := ReadHeader(p)
	if err != nil || h.Cwd != "/some/where" || h.ID != "id1" {
		t.Fatalf("%+v %v", h, err)
	}
	os.WriteFile(filepath.Join(d, "bad.jsonl"), []byte("not json\n"), 0o644)
	if _, err := ReadHeader(filepath.Join(d, "bad.jsonl")); err == nil {
		t.Error("expected error")
	}
	os.WriteFile(filepath.Join(d, "empty.jsonl"), nil, 0o644)
	if _, err := ReadHeader(filepath.Join(d, "empty.jsonl")); err == nil {
		t.Error("expected error")
	}
}
