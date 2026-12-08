package pi

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Claim is one record of the session manager's live-session registry: a running
// Pi process that has a session open. The package
// (@vanillagreen/pi-session-manager) writes one file per extension runtime to
// <agentDir>/kendex/pi-session-manager/live/<pid>-<uuid>.json.
type Claim struct {
	PID         int    `json:"pid"`
	Cwd         string `json:"cwd"`
	SessionFile string `json:"sessionFile"`
	SessionID   string `json:"sessionId"`
}

// ClaimsDir is where the live-session records live for a Pi profile.
func ClaimsDir(agentDir string) string {
	return filepath.Join(agentDir, "kendex", "pi-session-manager", "live")
}

// LiveClaims reads every readable record whose process is still running. It
// never deletes anything: the registry belongs to the session manager. Records
// still being written (".json.tmp"), unreadable records and dead pids are
// skipped. A missing registry (package not installed) yields nothing.
func LiveClaims(agentDir string) []Claim {
	ents, err := os.ReadDir(ClaimsDir(agentDir))
	if err != nil {
		return nil
	}
	var out []Claim
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(ClaimsDir(agentDir), e.Name()))
		if err != nil {
			continue
		}
		var c Claim
		if json.Unmarshal(b, &c) != nil || c.PID <= 0 || c.SessionFile == "" {
			continue
		}
		if !pidAlive(c.PID) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// FindClaim returns a live claim on the session (matched by canonical file path
// or by session id), ignoring the given pids (creampi's own Pi child).
func FindClaim(agentDir, sessionFile, sessionID string, ignore ...int) (Claim, bool) {
	want := canonical(sessionFile)
	for _, c := range LiveClaims(agentDir) {
		skip := false
		for _, p := range ignore {
			if c.PID == p {
				skip = true
			}
		}
		if skip {
			continue
		}
		if (sessionID != "" && c.SessionID == sessionID) || canonical(c.SessionFile) == want {
			return c, true
		}
	}
	return Claim{}, false
}

func canonical(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// pidAlive treats a process we may not signal as alive, like the session
// manager does.
func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
