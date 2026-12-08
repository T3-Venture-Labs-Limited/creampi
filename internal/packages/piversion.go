package packages

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"
)

// LatestPiURL is where Pi itself asks for its newest version.
const LatestPiURL = "https://pi.dev/api/latest-version"

// ErrPiVersion is every failure to learn a Pi version. It never carries response text.
var ErrPiVersion = errors.New("could not check for a newer Pi")

// OfflineEnv says whether Pi's own offline switch is set. Pi skips its version check then, and so
// does creampi.
func OfflineEnv(getenv func(string) string) bool {
	switch strings.ToLower(strings.TrimSpace(getenv("PI_OFFLINE"))) {
	case "", "0", "false", "no":
		return false
	}
	return true
}

// LatestPi asks the service for the newest Pi version. The address must be https (or loopback in
// tests); a redirect to another host is refused. Nothing is sent but the request itself.
func LatestPi(ctx context.Context, endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") {
		return "", ErrPiVersion
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", ErrPiVersion
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "creampi")
	hc := &http.Client{CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if r.URL.Host != u.Host {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	resp, err := hc.Do(req)
	if err != nil {
		return "", ErrPiVersion
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", ErrPiVersion
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", ErrPiVersion
	}
	var d struct {
		OK      *bool   `json:"ok"`
		Version *string `json:"version"`
	}
	if json.Unmarshal(body, &d) != nil || d.Version == nil || (d.OK != nil && !*d.OK) {
		return "", ErrPiVersion
	}
	if _, ok := parseVersion(strings.TrimPrefix(*d.Version, "v")); !ok {
		return "", ErrPiVersion
	}
	return strings.TrimPrefix(*d.Version, "v"), nil
}

// InstalledPi is what `pi --version` prints, for the pi at path.
func InstalledPi(ctx context.Context, path string, env []string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = env
	if env == nil {
		cmd.Env = os.Environ()
	}
	out, err := cmd.Output()
	if err != nil {
		return "", ErrPiVersion
	}
	v := strings.TrimPrefix(strings.TrimSpace(strings.Fields(string(out) + " ")[0]), "v")
	if _, ok := parseVersion(v); !ok {
		return "", ErrPiVersion
	}
	return v, nil
}
