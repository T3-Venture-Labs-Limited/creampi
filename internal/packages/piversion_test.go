package packages

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func serveJSON(t *testing.T, code int, body string) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestLatestPiReadsTheVersion(t *testing.T) {
	for body, want := range map[string]string{
		`{"ok":true,"version":"1.4.0","packageName":"x"}`: "1.4.0",
		`{"version":"v2.0.1-beta.1"}`:                     "2.0.1-beta.1",
	} {
		got, err := LatestPi(context.Background(), serveJSON(t, 200, body))
		if err != nil || got != want {
			t.Errorf("%s → %q, %v", body, got, err)
		}
	}
}

func TestLatestPiFailuresAreOneFixedErrorAndNeverEchoTheBody(t *testing.T) {
	for _, c := range []struct {
		code int
		body string
	}{{200, `{"ok":false}`}, {200, `{"ok":true}`}, {200, `{"version":"banana"}`}, {200, `not json`}, {500, `{"version":"1.4.0"}`}, {404, ``}} {
		_, err := LatestPi(context.Background(), serveJSON(t, c.code, c.body))
		if err != ErrPiVersion {
			t.Errorf("%d %q: %v", c.code, c.body, err)
		}
	}
	if _, err := LatestPi(context.Background(), "http://pi.dev/api/latest-version"); err != ErrPiVersion {
		t.Error("plain http to a real host is refused")
	}
	if _, err := LatestPi(context.Background(), "::bad"); err != ErrPiVersion {
		t.Error("a bad address is refused")
	}
}

func TestLatestPiRefusesARedirectToAnotherHost(t *testing.T) {
	other := serveJSON(t, 200, `{"version":"9.9.9"}`)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other, http.StatusFound)
	}))
	t.Cleanup(redirect.Close)
	if _, err := LatestPi(context.Background(), redirect.URL); err != ErrPiVersion {
		t.Errorf("err = %v", err)
	}
}

func TestInstalledPiReadsPiVersion(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "pi")
	_ = os.WriteFile(good, []byte("#!/bin/sh\necho 1.3.0\n"), 0o755)
	if v, err := InstalledPi(context.Background(), good, nil); err != nil || v != "1.3.0" {
		t.Errorf("%q %v", v, err)
	}
	bad := filepath.Join(dir, "bad")
	_ = os.WriteFile(bad, []byte("#!/bin/sh\necho hello\n"), 0o755)
	if _, err := InstalledPi(context.Background(), bad, nil); err != ErrPiVersion {
		t.Errorf("err = %v", err)
	}
	if _, err := InstalledPi(context.Background(), filepath.Join(dir, "none"), nil); err != ErrPiVersion {
		t.Errorf("err = %v", err)
	}
}

func TestOfflineEnvFollowsPisOwnSwitch(t *testing.T) {
	for v, want := range map[string]bool{"": false, "0": false, "false": false, "1": true, "true": true, "yes": true} {
		if got := OfflineEnv(func(string) string { return v }); got != want {
			t.Errorf("PI_OFFLINE=%q → %v", v, got)
		}
	}
}
