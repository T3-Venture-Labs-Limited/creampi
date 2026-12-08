package app

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/health"
)

// An outside health check's alerts: the `healthFile` setting names a JSON file that a job outside creampi
// writes, `{"generated_at": RFC 3339, "alerts": [{"level", "text"}]}`. creampi reads it once at start and puts its errors
// and warnings in /notifications. It never runs the check or contacts a server.

type healthFileMsg struct{ notices []health.Notice }

const healthFileMax = 1 << 20

// healthFilePath resolves the setting: ~ and relative paths are taken from the home folder.
func healthFilePath(setting, home string) string {
	p := strings.TrimSpace(setting)
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(home, p)
	}
	return filepath.Clean(p)
}

// parseHealthFile turns the file into notices: errors and warnings, an age warning past two days.
func parseHealthFile(name string, b []byte, readErr error, now time.Time) []health.Notice {
	if readErr != nil {
		return []health.Notice{{Level: "warning", Text: "health check: cannot read " + name + ": " + readErr.Error()}}
	}
	var f struct {
		GeneratedAt string `json:"generated_at"`
		Alerts      []struct {
			Level string `json:"level"`
			Text  string `json:"text"`
		} `json:"alerts"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return []health.Notice{{Level: "warning", Text: "health check: " + name + " is not valid JSON"}}
	}
	var out []health.Notice
	for _, a := range f.Alerts {
		if (a.Level == "error" || a.Level == "warning") && strings.TrimSpace(a.Text) != "" {
			out = append(out, health.Notice{Level: a.Level, Text: "health check: " + strings.TrimSpace(a.Text)})
		}
	}
	if t, err := time.Parse(time.RFC3339, f.GeneratedAt); err == nil {
		if age := now.Sub(t); age > 48*time.Hour {
			out = append(out, health.Notice{Level: "warning", Text: fmt.Sprintf("health check: %s is %d days old: is the job that writes it still running?", name, int(age.Hours()/24))})
		}
	}
	return out
}

// readHealthFile reads the file in the background; nothing when the setting is empty.
func (m *Model) readHealthFile() tea.Cmd {
	setting := m.healthFile
	if strings.TrimSpace(setting) == "" {
		return nil
	}
	now := m.now()
	return func() tea.Msg {
		home, _ := os.UserHomeDir()
		path := healthFilePath(setting, home)
		var b []byte
		f, err := os.Open(path)
		if err == nil {
			b, err = io.ReadAll(io.LimitReader(f, healthFileMax))
			_ = f.Close()
		}
		return healthFileMsg{notices: parseHealthFile(setting, b, err, now)}
	}
}
