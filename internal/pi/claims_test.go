package pi

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// testdata/claims/record.json is a record in the exact shape the installed
// session manager writes (checked against a real one, paths replaced).
func writeClaim(t *testing.T, agentDir, name string, pid int, file string) {
	t.Helper()
	tpl, err := os.ReadFile("testdata/claims/record.json")
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	if err := json.Unmarshal(tpl, &rec); err != nil {
		t.Fatal(err)
	}
	rec["pid"], rec["sessionFile"] = pid, file
	s, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	d := ClaimsDir(agentDir)
	if err := os.MkdirAll(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, name), append(s, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func deadPid(t *testing.T) int {
	t.Helper()
	c := exec.Command("true")
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	return c.Process.Pid
}

func TestLiveClaimBlocksMatchByFileOrID(t *testing.T) {
	ad := t.TempDir()
	f := filepath.Join(ad, "sessions", "a.jsonl")
	writeClaim(t, ad, "123-abc.json", os.Getpid(), f)
	if c, ok := FindClaim(ad, f, ""); !ok || c.PID != os.Getpid() {
		t.Fatalf("by file: %+v %v", c, ok)
	}
	other := filepath.Join(ad, "sessions", "moved.jsonl")
	if _, ok := FindClaim(ad, other, "01a133b6-44ec-706a-9871-f3b025d38a27"); !ok {
		t.Fatal("by id not found")
	}
	if _, ok := FindClaim(ad, other, "other-id"); ok {
		t.Fatal("unrelated session matched")
	}
}

func TestOwnChildClaimIsIgnored(t *testing.T) {
	ad := t.TempDir()
	f := filepath.Join(ad, "a.jsonl")
	writeClaim(t, ad, "1-a.json", os.Getpid(), f)
	if _, ok := FindClaim(ad, f, "", os.Getpid()); ok {
		t.Fatal("own pid should be ignored")
	}
}

func TestDeadUnreadableAndPartialRecordsAreSkipped(t *testing.T) {
	ad := t.TempDir()
	f := filepath.Join(ad, "a.jsonl")
	writeClaim(t, ad, "1-dead.json", deadPid(t), f)
	writeClaim(t, ad, "2-writing.json.tmp", os.Getpid(), f)
	if err := os.WriteFile(filepath.Join(ClaimsDir(ad), "3-bad.json"), []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ClaimsDir(ad), "4-partial.json"), []byte(`{"pid":`+strconv.Itoa(os.Getpid())+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LiveClaims(ad); len(got) != 0 {
		t.Fatalf("expected nothing, got %+v", got)
	}
	// and nothing was deleted
	ents, _ := os.ReadDir(ClaimsDir(ad))
	if len(ents) != 4 {
		t.Fatalf("registry modified: %d files", len(ents))
	}
}

func TestSymlinkedSessionPathMatches(t *testing.T) {
	ad := t.TempDir()
	real := filepath.Join(ad, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(real, "s.jsonl")
	if err := os.WriteFile(f, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ad, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	writeClaim(t, ad, "1-a.json", os.Getpid(), filepath.Join(link, "s.jsonl"))
	if _, ok := FindClaim(ad, f, ""); !ok {
		t.Fatal("symlinked path should match")
	}
}

func TestMissingRegistryMeansNoClaims(t *testing.T) {
	if got := LiveClaims(t.TempDir()); got != nil {
		t.Fatal(got)
	}
}

// The fixture must still parse as a real record written by the installed
// package, when one exists on this machine.
func TestRealRecordShapeParses(t *testing.T) {
	home, _ := os.UserHomeDir()
	ents, err := os.ReadDir(ClaimsDir(filepath.Join(home, ".pi", "agent")))
	if err != nil || len(ents) == 0 {
		t.Skip("no real claim records here")
	}
	for _, e := range ents {
		b, _ := os.ReadFile(filepath.Join(ClaimsDir(filepath.Join(home, ".pi", "agent")), e.Name()))
		var c Claim
		if err := json.Unmarshal(b, &c); err == nil && c.PID > 0 && c.SessionFile != "" && c.SessionID != "" {
			return
		}
	}
	t.Fatal("no real record parsed into Claim")
}
