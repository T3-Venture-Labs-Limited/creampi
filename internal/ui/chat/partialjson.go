package chat

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// PartialJSON reads the JSON object a model is still writing. The text may end
// anywhere: inside a string, between a key and its value, halfway through a
// number. It closes what is open, and when that is still not valid it drops the
// last unfinished member and tries again, so what comes back is always whole
// members, with the last string cut where the text stopped. ok is false when no
// member can be made yet (an empty object is not a result).
func PartialJSON(s string) (obj map[string]any, ok bool) {
	for cut := len(s); cut > 0; {
		var m map[string]any
		if json.Unmarshal([]byte(closeJSON(s[:cut])), &m) == nil && len(m) > 0 {
			return m, true
		}
		cut = lastComma(s[:cut])
	}
	return nil, false
}

// closeJSON appends whatever closes the strings, arrays and objects s leaves open.
func closeJSON(s string) string {
	for i := 0; i < utf8.UTFMax && len(s) > 0; i++ { // a character cut in half
		if r, size := utf8.DecodeLastRuneInString(s); r != utf8.RuneError || size != 1 {
			break
		}
		s = s[:len(s)-1]
	}
	var stack []byte // the closers still owed, innermost last
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case c == '"':
			inStr = !inStr
		case inStr:
		case c == '{':
			stack = append(stack, '}')
		case c == '[':
			stack = append(stack, ']')
		case (c == '}' || c == ']') && len(stack) > 0:
			stack = stack[:len(stack)-1]
		}
	}
	if inStr {
		s = trimEscape(s)
		s += `"`
	}
	t := strings.TrimRight(s, " \t\r\n")
	if strings.HasSuffix(t, ":") { // a key whose value has not started
		s = t + "null"
	}
	var sb strings.Builder
	sb.WriteString(s)
	for i := len(stack) - 1; i >= 0; i-- {
		sb.WriteByte(stack[i])
	}
	return sb.String()
}

// trimEscape drops an escape sequence the text stopped in the middle of: a lone
// backslash, or a \u with fewer than four hex digits.
func trimEscape(s string) string {
	if i := strings.LastIndexByte(s, '\\'); i >= 0 {
		tail := s[i:]
		switch {
		case len(tail) == 1:
			return s[:i]
		case tail[1] == 'u' && len(tail) < 6:
			return s[:i]
		}
	}
	return s
}

// lastComma is the index of the last comma that is not inside a string, or 0 when
// there is none.
func lastComma(s string) int {
	last := 0
	inStr, esc := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case c == '"':
			inStr = !inStr
		case !inStr && c == ',':
			last = i
		}
	}
	return last
}
