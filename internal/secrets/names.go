// Package secrets keeps a profile's secret environment variables in a file only its owner can read,
// reads and patches that file safely, decides which variable names may be set, and hides the values
// in text. A name must be a legal variable name and not one that changes which programs run, where
// they look, or creampi's own plumbing (see Reserved).
package secrets

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Limits: a huge value makes every exec fail with E2BIG, so both are capped.
const (
	MaxValue = 8 << 10
	MaxFile  = 64 << 10
)

var (
	envName     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	requestName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
)

// reservedExact and reservedPrefix are names a secret must never set: they change which programs run,
// where they look, or creampi's own plumbing.
var (
	reservedExact = map[string]bool{
		"PATH": true, "HOME": true, "SHELL": true, "USER": true, "LOGNAME": true, "PWD": true, "TERM": true,
		"NODE_OPTIONS": true, "NODE_PATH": true, "BASH_ENV": true, "ENV": true, "IFS": true,
		"GIT_SSH_COMMAND": true, "GIT_SSH": true, "GIT_ASKPASS": true, "SSH_ASKPASS": true, "GIT_EXEC_PATH": true,
		"EDITOR": true, "VISUAL": true, "PAGER": true, "LESSOPEN": true,
		"PROMPT_COMMAND": true, "SHELLOPTS": true, "BASHOPTS": true, "PS4": true,
		"RUBYOPT": true, "PERL5OPT": true, "JAVA_TOOL_OPTIONS": true,
		"NODE_EXTRA_CA_CERTS": true, "CURL_CA_BUNDLE": true, "REQUESTS_CA_BUNDLE": true,
		"HTTP_PROXY": true, "HTTPS_PROXY": true, "ALL_PROXY": true, "NO_PROXY": true,
		"http_proxy": true, "https_proxy": true, "all_proxy": true, "no_proxy": true,
	}
	reservedPrefix = []string{"LD_", "DYLD_", "PYTHON", "GIT_CONFIG", "SSL_CERT_", "PI_", "CREAMPI_", "TMUX", "XDG_", "BASH_FUNC_"}
)

// Reserved reports whether name may never be set from the secrets file or by the agent.
func Reserved(name string) bool {
	if reservedExact[name] {
		return true
	}
	for _, p := range reservedPrefix {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// ValidName checks a name read from the file: a legal variable name that is not reserved.
func ValidName(name string) error {
	if !envName.MatchString(name) {
		return fmt.Errorf("%q is not a variable name", Clip(name, 40))
	}
	if Reserved(name) {
		return fmt.Errorf("%s is reserved and cannot be set here", name)
	}
	return nil
}

// ValidRequestName checks a name the agent asks for or the user adds: upper case, 2 to 64 characters,
// and not reserved.
func ValidRequestName(name string) error {
	if !requestName.MatchString(name) {
		return errors.New("a secret's name is upper case letters, digits and underscores, starting with a letter (2 to 64 characters)")
	}
	if Reserved(name) {
		return fmt.Errorf("%s is reserved and cannot be set here", name)
	}
	return nil
}

// ValidValue checks a value before it is saved.
func ValidValue(v string) error {
	switch {
	case v == "":
		return errors.New("the value is empty")
	case len(v) > MaxValue:
		return fmt.Errorf("the value is longer than %d KB", MaxValue>>10)
	case strings.ContainsRune(v, 0):
		return errors.New("the value has a NUL byte")
	}
	return nil
}

// Clip cuts s to at most n bytes on a rune boundary, adding … when it was cut.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && (s[cut]&0xC0) == 0x80 {
		cut--
	}
	return s[:cut] + "…"
}

// CleanReason makes text an agent wrote safe to show as a quotation: one line, with control
// characters, escape sequences and Unicode format characters (bidirectional overrides, zero-width
// marks) removed, at most max runes.
func CleanReason(s string, max int) string {
	const (
		plain = iota
		afterEsc
		csi // ESC [ ... final byte @-~
		osc // ESC ] ... BEL or ESC \
	)
	var b strings.Builder
	n, state := 0, plain
	prevEsc := false
	for _, r := range s {
		switch state {
		case afterEsc:
			switch {
			case r == '[':
				state = csi
			case r == ']':
				state = osc
			default:
				state = plain // a one-character escape such as ESC c
			}
			continue
		case csi:
			if r >= '@' && r <= '~' {
				state = plain
			}
			continue
		case osc:
			if r == 0x07 || (prevEsc && r == '\\') {
				state = plain
			}
			prevEsc = r == 0x1b
			continue
		}
		switch {
		case r == 0x1b:
			state = afterEsc
			continue
		case r == '\n' || r == '\r' || r == '\t':
			r = ' '
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			continue
		case isFormat(r):
			continue
		case r == '“' || r == '”' || r == '"' || r == '„' || r == '‟' || r == '«' || r == '»':
			r = '\'' // a quotation mark would let the text close creampi's own quotation and pass as creampi's
		}
		if n >= max {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// isFormat reports Unicode format characters that can hide or reorder text.
func isFormat(r rune) bool {
	if unicode.Is(unicode.Cf, r) {
		return true // bidirectional controls, zero-width marks, soft hyphen, tag characters
	}
	switch {
	case r == 0x034f, r == 0x115f, r == 0x1160, r == 0x3164, r == 0xffa0, // combining and filler characters that draw nothing
		r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef: // variation selectors
		return true
	}
	return false
}
