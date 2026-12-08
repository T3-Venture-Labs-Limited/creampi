package overrides

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestSetGetAndPersist(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "o.json")
	s := Open(p)
	if !s.Get("/s/a.jsonl").Empty() {
		t.Fatal("new store not empty")
	}
	if err := s.SetSkill("/s/a.jsonl", "/skills/x/SKILL.md", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSkill("/s/a.jsonl", "/skills/a/SKILL.md", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMemoryOff("/s/a.jsonl", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSkill("/s/b.jsonl", "/skills/x/SKILL.md", true); err != nil {
		t.Fatal(err)
	}
	re := Open(p) // another process reads it
	got := re.Get("/s/a.jsonl")
	if !reflect.DeepEqual(got.SkillsOff, []string{"/skills/a/SKILL.md", "/skills/x/SKILL.md"}) || !got.MemoryOff {
		t.Fatalf("%+v", got)
	}
	if re.Get("/s/b.jsonl").MemoryOff || len(re.Get("/s/b.jsonl").SkillsOff) != 1 {
		t.Fatalf("sessions leaked into each other: %+v", re.Get("/s/b.jsonl"))
	}
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", st, err)
	}
	if ds, _ := os.Stat(filepath.Dir(p)); ds.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", ds.Mode())
	}
}

func TestTurningBackOnRemovesEntriesAndEmptyRecords(t *testing.T) {
	p := filepath.Join(t.TempDir(), "o.json")
	s := Open(p)
	_ = s.SetSkill("/s/a.jsonl", "/x", true)
	_ = s.SetSkill("/s/a.jsonl", "/x", false)
	_ = s.SetMemoryOff("/s/a.jsonl", true)
	_ = s.SetMemoryOff("/s/a.jsonl", false)
	if !Open(p).Get("/s/a.jsonl").Empty() {
		t.Fatal("not empty after switching everything back on")
	}
	if b, _ := os.ReadFile(p); string(b) != "{}" {
		t.Fatalf("an empty record was kept: %s", b)
	}
}

func TestNoSessionFileIsRefusedAndGarbageIsIgnored(t *testing.T) {
	p := filepath.Join(t.TempDir(), "o.json")
	if err := Open(p).SetMemoryOff("", true); err == nil {
		t.Fatal("a switch with no session file must be refused")
	}
	_ = os.WriteFile(p, []byte("{not json"), 0o600)
	if s := Open(p); !s.Get("x").Empty() {
		t.Fatal("garbage")
	}
}

// Found in the live run: an empty session gets a new file name (new timestamp,
// same id) on every restart, so switches keyed by the path were lost on Apply.
func TestSwitchesFollowTheSessionIdAcrossARenamedFile(t *testing.T) {
	s := Open(filepath.Join(t.TempDir(), "o.json"))
	first := "/s/--work--/2026-10-17T09-41-41-748Z_a493f74f-8bc5-47fe-812c-5251560cac0f.jsonl"
	renamed := "/s/--work--/2026-10-17T09-42-39-575Z_a493f74f-8bc5-47fe-812c-5251560cac0f.jsonl"
	other := "/s/--work--/2026-10-17T09-42-39-575Z_bbbbbbbb-8bc5-47fe-812c-5251560cac0f.jsonl"
	if err := s.SetMemoryOff(first, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSkill(first, "/skills/a/SKILL.md", true); err != nil {
		t.Fatal(err)
	}
	if got := s.Get(renamed); !got.MemoryOff || len(got.SkillsOff) != 1 {
		t.Fatalf("lost across the rename: %+v", got)
	}
	if !s.Get(other).Empty() {
		t.Fatal("another session must not inherit them")
	}
	// reopened from disk
	again := Open(s.path)
	if !again.Get(renamed).MemoryOff {
		t.Fatal("not saved")
	}
	// turning it back on removes the entry
	_ = again.SetMemoryOff(renamed, false)
	_ = again.SetSkill(renamed, "/skills/a/SKILL.md", false)
	if !again.Get(first).Empty() {
		t.Fatalf("%+v", again.Get(first))
	}
}

func TestEntriesSavedByPathBeforeStillWorkAndMoveToTheIdKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "o.json")
	file := "/s/2026-10-17T09-41-41-748Z_a493f74f-8bc5-47fe-812c-5251560cac0f.jsonl"
	if err := os.WriteFile(path, []byte(`{"`+file+`":{"memoryOff":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Open(path)
	if !s.Get(file).MemoryOff {
		t.Fatal("an old entry was not read")
	}
	if err := s.SetSkill(file, "/x/SKILL.md", true); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), file) || !strings.Contains(string(b), "id:a493f74f") {
		t.Fatalf("%s", b)
	}
	if got := s.Get(file); !got.MemoryOff || len(got.SkillsOff) != 1 {
		t.Fatalf("%+v", got)
	}
}
