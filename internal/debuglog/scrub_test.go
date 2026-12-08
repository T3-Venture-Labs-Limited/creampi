package debuglog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScrubIsAppliedToEveryLineBeforeItIsWritten(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.log")
	l, err := Open(p, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Scrub = func(s string) string { return strings.ReplaceAll(s, "sk-secret-value-1", "‹X›") }
	l.Printf("pi stderr: token is %s here", "sk-secret-value-1")
	l.Printf("plain")
	b, _ := os.ReadFile(p)
	if strings.Contains(string(b), "sk-secret") || !strings.Contains(string(b), "token is ‹X› here") || !strings.Contains(string(b), "plain") {
		t.Errorf("%s", b)
	}
}
