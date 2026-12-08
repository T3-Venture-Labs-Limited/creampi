package shell

import "github.com/charmbracelet/x/ansi"

// StripANSI removes escape sequences from text.
func StripANSI(s string) string { return ansi.Strip(s) }
