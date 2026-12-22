package pack

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestRealInstall downloads everything, as a new user's first start does. It needs the network: set CREAMPI_TEST_DOWNLOAD
// to a folder to run it.
func TestRealInstall(t *testing.T) {
	dir := os.Getenv("CREAMPI_TEST_DOWNLOAD")
	if dir == "" {
		t.Skip("set CREAMPI_TEST_DOWNLOAD to a folder to download the real set")
	}
	s := Store{Dir: dir}
	began := time.Now()
	last := ""
	if err := s.Install(context.Background(), HTTPGet, func(m string) { last = m }); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s in %v, last said %q", dir, time.Since(began).Round(time.Second), last)
	for _, it := range Items() {
		for _, e := range append(append(append([]string{}, it.entries...), it.skills...), it.prompts...) {
			if p := s.root(it) + "/" + e; !exists(p) {
				t.Errorf("%s: %s is not there", it.ID, p)
			}
		}
	}
}
