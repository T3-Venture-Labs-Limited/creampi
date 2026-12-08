package render

import (
	"strings"
	"testing"

	xansi "github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// ---- one left margin -----------------------------------

func firstCol(s string) int {
	n := 0
	for n < len(s) && s[n] == ' ' {
		n++
	}
	return n
}

func TestEveryBlockStartsAtTheSameColumn(t *testing.T) {
	m := NewMarkdown(theme.Charm())
	src := "# Heading\n\n## Second\n\nA paragraph.\n\n- item\n\n1. first\n\n> quote\n\n```go\ncode()\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n"
	for _, l := range m.Lines(src, 50) {
		st := xansi.Strip(l)
		if strings.TrimSpace(st) == "" {
			continue
		}
		if firstCol(st) != 0 {
			t.Errorf("starts at column %d: %q", firstCol(st), st)
		}
	}
}

func TestTableColumnsStillLineUpAfterTheMarginIsRemoved(t *testing.T) {
	m := NewMarkdown(theme.Charm())
	var cols []int
	for _, l := range m.Lines("| aaaa | b |\n|---|---|\n| 1 | 2 |\n| 333 | 44 |\n", 50) {
		st := xansi.Strip(l)
		if i := strings.IndexAny(st, "│┼"); i >= 0 {
			cols = append(cols, xansi.StringWidth(st[:i]))
		}
	}
	if len(cols) != 4 {
		t.Fatalf("rows %v", cols)
	}
	for _, c := range cols {
		if c != cols[0] {
			t.Fatalf("separators at %v", cols)
		}
	}
}
