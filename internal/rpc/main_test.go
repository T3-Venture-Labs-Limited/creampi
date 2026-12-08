package rpc

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/fakepi"
)

func TestMain(m *testing.M) {
	fakepi.MaybeRun() // exits when run as the fake
	os.Exit(m.Run())
}

func startFake(t *testing.T, s fakepi.Script) (*Client, *sink) {
	t.Helper()
	b, _ := json.Marshal(s)
	d := &sink{}
	c, err := Start(Config{
		Path: os.Args[0], Dir: t.TempDir(), Diag: d,
		Env: append(os.Environ(), fakepi.EnvOn+"=1", fakepi.EnvScript+"="+string(b)),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Shutdown(0) })
	return c, d
}
