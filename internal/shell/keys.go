package shell

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// EncodeKey turns a key name such as "enter", "ctrl+c", "alt+x", "shift+tab",
// "ctrl+up" or "f5" into the bytes a terminal sends for it. appCursor says the
// program turned on application cursor keys (DECCKM), which changes the bare
// arrow, home and end keys.
func EncodeKey(name string, appCursor bool) ([]byte, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(name)), "+")
	if name == "+" || strings.HasSuffix(name, "++") { // the plus key itself
		parts = append(strings.Split(strings.TrimSuffix(strings.ToLower(name), "+"), "+"), "+")
	}
	base := parts[len(parts)-1]
	var ctrl, alt, shift bool
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "ctrl", "control", "c":
			ctrl = true
		case "alt", "meta", "m", "opt", "option":
			alt = true
		case "shift", "s":
			shift = true
		case "":
		default:
			return nil, fmt.Errorf("unknown key modifier %q in %q", m, name)
		}
	}
	mod := 1
	if shift {
		mod += 1
	}
	if alt {
		mod += 2
	}
	if ctrl {
		mod += 4
	}

	csi := func(final byte) []byte { // arrows, home, end: CSI [1;mod] final
		if mod > 1 {
			return fmt.Appendf(nil, "\x1b[1;%d%c", mod, final)
		}
		if appCursor {
			return []byte{0x1b, 'O', final}
		}
		return []byte{0x1b, '[', final}
	}
	tilde := func(n int) []byte {
		if mod > 1 {
			return fmt.Appendf(nil, "\x1b[%d;%d~", n, mod)
		}
		return fmt.Appendf(nil, "\x1b[%d~", n)
	}
	ss3 := func(final byte) []byte { // F1-F4
		if mod > 1 {
			return fmt.Appendf(nil, "\x1b[1;%d%c", mod, final)
		}
		return []byte{0x1b, 'O', final}
	}
	withAlt := func(b []byte) []byte {
		if alt {
			return append([]byte{0x1b}, b...)
		}
		return b
	}

	switch base {
	case "enter", "return":
		return withAlt([]byte{'\r'}), nil
	case "tab":
		if shift {
			return withAlt([]byte("\x1b[Z")), nil
		}
		return withAlt([]byte{'\t'}), nil
	case "esc", "escape":
		return []byte{0x1b}, nil
	case "backspace", "bs":
		if ctrl {
			return withAlt([]byte{0x08}), nil
		}
		return withAlt([]byte{0x7f}), nil
	case "space":
		if ctrl {
			return withAlt([]byte{0}), nil
		}
		return withAlt([]byte{' '}), nil
	case "up":
		return csi('A'), nil
	case "down":
		return csi('B'), nil
	case "right":
		return csi('C'), nil
	case "left":
		return csi('D'), nil
	case "home":
		return csi('H'), nil
	case "end":
		return csi('F'), nil
	case "delete", "del":
		return tilde(3), nil
	case "insert", "ins":
		return tilde(2), nil
	case "pageup", "pgup", "page_up":
		return tilde(5), nil
	case "pagedown", "pgdn", "page_down":
		return tilde(6), nil
	case "f1":
		return ss3('P'), nil
	case "f2":
		return ss3('Q'), nil
	case "f3":
		return ss3('R'), nil
	case "f4":
		return ss3('S'), nil
	}
	if strings.HasPrefix(base, "f") {
		if n, err := strconv.Atoi(base[1:]); err == nil {
			codes := map[int]int{5: 15, 6: 17, 7: 18, 8: 19, 9: 20, 10: 21, 11: 23, 12: 24}
			if c, ok := codes[n]; ok {
				return tilde(c), nil
			}
		}
	}
	// a single character
	if utf8.RuneCountInString(base) == 1 {
		r, _ := utf8.DecodeRuneInString(base)
		if ctrl {
			switch {
			case r >= 'a' && r <= 'z':
				return withAlt([]byte{byte(r-'a') + 1}), nil
			case r == '[':
				return withAlt([]byte{0x1b}), nil
			case r == '\\':
				return withAlt([]byte{0x1c}), nil
			case r == ']':
				return withAlt([]byte{0x1d}), nil
			case r == '^' || r == '6':
				return withAlt([]byte{0x1e}), nil
			case r == '_' || r == '-' || r == '/':
				return withAlt([]byte{0x1f}), nil
			case r == '@' || r == '2':
				return withAlt([]byte{0}), nil
			case r == '?':
				return withAlt([]byte{0x7f}), nil
			}
			return nil, fmt.Errorf("no control code for %q", name)
		}
		s := string(r)
		if shift {
			s = strings.ToUpper(s)
		}
		return withAlt([]byte(s)), nil
	}
	return nil, fmt.Errorf("unknown key %q", name)
}

// ParseHex reads byte values written as "0x1b", "1b" or "\x1b".
func ParseHex(items []string) ([]byte, error) {
	var out []byte
	for _, it := range items {
		s := strings.TrimSpace(it)
		s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X"), "\\x")
		v, err := strconv.ParseUint(s, 16, 8)
		if err != nil {
			return nil, fmt.Errorf("%q is not a byte in hex", it)
		}
		out = append(out, byte(v))
	}
	return out, nil
}
