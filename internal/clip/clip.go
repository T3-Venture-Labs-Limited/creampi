// Package clip puts plain text on the system clipboard: pbcopy on macOS, wl-copy or xclip
// elsewhere when installed, otherwise the terminal's clipboard escape (OSC 52).
package clip

import (
	"os/exec"
	"runtime"
	"strings"
)

// Method says how a copy was done.
type Method string

const (
	Pbcopy Method = "pbcopy"
	WlCopy Method = "wl-copy"
	Xclip  Method = "xclip"
	OSC52  Method = "terminal"
)

// Copier is replaceable in tests.
type Copier struct {
	GOOS     string // "" behaves as Linux
	LookPath func(string) (string, error)
	Run      func(name string, args []string, stdin string) error
}

// System is the real thing.
func System() Copier {
	return Copier{GOOS: runtime.GOOS, LookPath: exec.LookPath, Run: func(name string, args []string, stdin string) error {
		c := exec.Command(name, args...)
		c.Stdin = strings.NewReader(stdin)
		return c.Run()
	}}
}

// Copy tries the clipboard tools in order. It returns OSC52 when none worked,
// meaning the caller must emit the terminal escape itself.
func (c Copier) Copy(text string) Method {
	type tool struct {
		m    Method
		name string
		args []string
	}
	tools := []tool{{WlCopy, "wl-copy", nil}, {Xclip, "xclip", []string{"-selection", "clipboard"}}}
	if c.GOOS == "darwin" {
		tools = []tool{{Pbcopy, "pbcopy", nil}}
	}
	for _, t := range tools {
		if _, err := c.LookPath(t.name); err != nil {
			continue
		}
		if c.Run(t.name, t.args, text) == nil {
			return t.m
		}
	}
	return OSC52
}
