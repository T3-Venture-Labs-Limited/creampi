package worktree

import (
	"os"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
)

func TestMain(m *testing.M) {
	harness.UseCanonicalTempDir()
	os.Exit(m.Run())
}
