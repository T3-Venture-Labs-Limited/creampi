package main

import (
	"strings"
	"testing"
)

func TestSumAddsTheFirstColumn(t *testing.T) {
	got, err := Sum(strings.NewReader("1,a\n2,b\n"), Config{Delimiter: ","})
	if err != nil || got != 3 {
		t.Fatalf("Sum = %v, %v; want 3", got, err)
	}
}

func TestSumFindsANamedColumn(t *testing.T) {
	cfg := Config{Column: "amount", Delimiter: ";", SkipHeader: true}
	got, err := Sum(strings.NewReader("name;amount\ntea;2.5\ncake;4\n"), cfg)
	if err != nil || got != 6.5 {
		t.Fatalf("Sum = %v, %v; want 6.5", got, err)
	}
}
