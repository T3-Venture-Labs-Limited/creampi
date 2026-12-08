package pi

import (
	"strings"
	"testing"
	"time"
)

func TestChoose(t *testing.T) {
	sums := []Summary{{File: "a.jsonl", Name: "auth"}, {File: "b.jsonl", Name: "build"}}
	var out strings.Builder
	got, err := Choose(strings.NewReader("2\n"), &out, sums)
	if err != nil || got.File != "b.jsonl" || !strings.Contains(out.String(), "auth") {
		t.Fatalf("%+v %v %q", got, err, out.String())
	}
	if _, err := Choose(strings.NewReader("\n"), &out, sums); err == nil {
		t.Fatal("empty answer should cancel")
	}
	if _, err := Choose(strings.NewReader("9\n"), &out, sums); err == nil {
		t.Fatal("out of range should cancel")
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	if Age(now.Add(-2*time.Hour), now) != "2h" || Age(time.Time{}, now) != "" {
		t.Fatal(Age(now.Add(-2*time.Hour), now))
	}
}
