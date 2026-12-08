package rpc

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

type sink struct{ lines []string }

func (s *sink) Printf(f string, a ...any) { s.lines = append(s.lines, fmt.Sprintf(f, a...)) }

func all(t *testing.T, in string) ([]string, *sink) {
	t.Helper()
	s := &sink{}
	fr := NewFramer(strings.NewReader(in), s)
	var out []string
	for {
		b, err := fr.Next()
		if errors.Is(err, io.EOF) {
			return out, s
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(b))
	}
}

func TestCRLFAndFinalLineWithoutLF(t *testing.T) {
	got, _ := all(t, "{\"a\":1}\r\n{\"b\":2}\n{\"c\":3}")
	if len(got) != 3 || got[0] != `{"a":1}` || got[2] != `{"c":3}` {
		t.Fatalf("got %q", got)
	}
}

func TestUnicodeSeparatorsAreNotBoundaries(t *testing.T) {
	rec := "{\"t\":\"a\u2028b\u2029c\"}"
	got, s := all(t, rec+"\n")
	if len(got) != 1 || got[0] != rec || len(s.lines) != 0 {
		t.Fatalf("got %q diag %q", got, s.lines)
	}
}

func TestHugeRecord(t *testing.T) {
	big := "{\"x\":\"" + strings.Repeat("y", 20<<20) + "\"}"
	got, _ := all(t, big+"\n{\"after\":1}\n")
	if len(got) != 2 || len(got[0]) != len(big) || got[1] != `{"after":1}` {
		t.Fatalf("got %d records, first len %d", len(got), len(got[0]))
	}
}

func TestStrayLinesSkippedAndLogged(t *testing.T) {
	in := "EXT_CONSOLE_LOG\n{\"a\":1}\n{ not json }\n\n   \n[1,2]\n{\"b\":2}\n"
	got, s := all(t, in)
	if len(got) != 2 || got[0] != `{"a":1}` || got[1] != `{"b":2}` {
		t.Fatalf("got %q", got)
	}
	if len(s.lines) != 3 {
		t.Fatalf("diag %q", s.lines)
	}
}

func TestEncode(t *testing.T) {
	b, err := Encode(map[string]any{"type": "get_state"})
	if err != nil || string(b) != "{\"type\":\"get_state\"}\n" {
		t.Fatalf("%q %v", b, err)
	}
}
