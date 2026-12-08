package pi

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCompactionFile(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCountCompactionsCountsOnlyCompactionEntries(t *testing.T) {
	p := writeCompactionFile(t,
		`{"type":"session","id":"a","cwd":"/w"}`,
		`{"type":"message","id":"1","message":{"role":"user","content":"please compact the changelog"}}`,
		`{"type":"compaction","id":"2","parentId":"1","summary":"x","firstKeptEntryId":"1","tokensBefore":50000}`,
		`{"type":"message","id":"3","message":{"role":"assistant","content":[{"type":"text","text":"a \"compaction\" is a summary"}]}}`,
		`{"type": "compaction", "id": "4", "parentId": "3", "summary": "y", "firstKeptEntryId": "3", "tokensBefore": 61000}`,
		`{"type":"custom_message","customType":"compaction","id":"5"}`,
	)
	if got := CountCompactions(p); got != 2 {
		t.Fatalf("got %d, want 2", got)
	}
}

func TestCountCompactionsIsZeroForNoneMissingOrBrokenFiles(t *testing.T) {
	if got := CountCompactions(writeCompactionFile(t, `{"type":"session"}`, `not json "compaction"`)); got != 0 {
		t.Fatalf("none: %d", got)
	}
	if got := CountCompactions(filepath.Join(t.TempDir(), "missing.jsonl")); got != 0 {
		t.Fatalf("missing: %d", got)
	}
}

func TestCountCompactionsReadsAVeryLongLine(t *testing.T) {
	big := `{"type":"compaction","id":"2","summary":"` + strings.Repeat("x", 5<<20) + `"}`
	if got := CountCompactions(writeCompactionFile(t, big, big)); got != 2 {
		t.Fatalf("got %d, want 2: a summary can be large", got)
	}
}
