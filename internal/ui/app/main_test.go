package app

import (
	"fmt"
	"math/rand"
	"os"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

func TestMain(m *testing.M) {
	harness.UseCanonicalTempDir()
	os.Exit(m.Run())
}

// fixedTemp makes an empty folder whose path always has the same length (/tmp/ct-NNNNNNNN), for the
// golden tests whose window wraps or cuts a path: with t.TempDir() the golden would depend on where
// this machine keeps its temp folders. It is removed when the test ends.
func fixedTemp(t testing.TB) string {
	t.Helper()
	for i := 0; i < 100; i++ {
		dir := fmt.Sprintf("/tmp/ct-%08d", rand.Intn(100000000))
		if err := os.Mkdir(dir, 0o700); err == nil {
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			return dir
		}
	}
	t.Fatal("could not make a temp folder under /tmp")
	return ""
}
