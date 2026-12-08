package debuglog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCapRotateAndMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "debug.log")
	l, err := Open(p, 300)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for i := 0; i < 50; i++ {
		l.Printf("line %d %s", i, strings.Repeat("x", 20))
	}
	st, err := os.Stat(p)
	if err != nil || st.Size() > 300 {
		t.Fatalf("size %v err %v", st, err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
	}
	if _, err := os.Stat(p + ".1"); err != nil {
		t.Fatal("no rotation")
	}
	var nilLog *Log
	nilLog.Printf("must not panic")
}
