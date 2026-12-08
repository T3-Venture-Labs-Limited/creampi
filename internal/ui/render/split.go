package render

import "strings"

// SafeBoundary returns the largest byte offset B >= from such that src[:B] can
// be rendered on its own without changing how the rest renders (design D5).
// `from` must be a line start outside any code fence (it always is: previous
// boundaries are safe ones). It returns from if there is no new boundary.
//
// A boundary is safe after:
//   - a blank line that ends a block that cannot continue across blank lines
//     (not a list, table, block quote, HTML block or indented code), or
//   - a closing code fence.
//
// Conservative on purpose: when unsure it does not cut, and the final
// render of the whole message replaces the stitched output anyway.
func SafeBoundary(src string, from int) int {
	best := from
	inFence := false
	var fenceCh byte
	fenceLen := 0
	blockFirst := "" // first line of the current block
	pos := from
	for pos < len(src) {
		nl := strings.IndexByte(src[pos:], '\n')
		var line string
		var next int
		if nl < 0 {
			break // incomplete last line: never a boundary
		}
		line = src[pos : pos+nl]
		next = pos + nl + 1

		if ch, n, ok := fenceMarker(line); ok {
			switch {
			case !inFence:
				inFence, fenceCh, fenceLen = true, ch, n
				if blockFirst == "" {
					blockFirst = line
				}
			case ch == fenceCh && n >= fenceLen && strings.TrimSpace(line[strings.IndexByte(line, ch):]) == strings.Repeat(string(ch), n):
				inFence = false
				if !continuesAcrossBlank(blockFirst) {
					best = next
				}
			}
			pos = next
			continue
		}
		if inFence {
			pos = next
			continue
		}
		if strings.TrimSpace(line) == "" {
			if blockFirst != "" && !continuesAcrossBlank(blockFirst) {
				best = next
			}
			blockFirst = ""
		} else if blockFirst == "" {
			blockFirst = line
		}
		pos = next
	}
	return best
}

// fenceMarker recognises ``` or ~~~ fences (up to 3 spaces of indent).
func fenceMarker(line string) (ch byte, n int, ok bool) {
	i := 0
	for i < len(line) && i < 4 && line[i] == ' ' {
		i++
	}
	if i >= 4 || i >= len(line) {
		return 0, 0, false
	}
	c := line[i]
	if c != '`' && c != '~' {
		return 0, 0, false
	}
	j := i
	for j < len(line) && line[j] == c {
		j++
	}
	if j-i < 3 {
		return 0, 0, false
	}
	if c == '`' && strings.IndexByte(line[j:], '`') >= 0 { // `` ` `` inline code, not a fence
		return 0, 0, false
	}
	return c, j - i, true
}

// continuesAcrossBlank reports whether a block that starts with this line can
// continue after a blank line (lists, quotes, tables, HTML, indented code).
func continuesAcrossBlank(first string) bool {
	t := strings.TrimLeft(first, " ")
	if len(first)-len(t) >= 4 || strings.HasPrefix(first, "\t") {
		return true // indented code
	}
	switch {
	case strings.HasPrefix(t, "- "), strings.HasPrefix(t, "* "), strings.HasPrefix(t, "+ "),
		strings.HasPrefix(t, ">"), strings.HasPrefix(t, "|"), strings.HasPrefix(t, "<"):
		return true
	}
	// ordered list: digits then . or )
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	if i > 0 && i < len(t) && (t[i] == '.' || t[i] == ')') && (i+1 == len(t) || t[i+1] == ' ') {
		return true
	}
	return false
}

// OpenFenceStart returns the byte offset of an unclosed code fence's opening
// line in src, or -1 if every fence is closed.
func OpenFenceStart(src string) int {
	inFence := false
	var fenceCh byte
	fenceLen, start := 0, -1
	pos := 0
	for pos < len(src) {
		nl := strings.IndexByte(src[pos:], '\n')
		end := len(src)
		next := len(src)
		if nl >= 0 {
			end, next = pos+nl, pos+nl+1
		}
		line := src[pos:end]
		if ch, n, ok := fenceMarker(line); ok {
			if !inFence {
				inFence, fenceCh, fenceLen, start = true, ch, n, pos
			} else if ch == fenceCh && n >= fenceLen {
				inFence, start = false, -1
			}
		}
		pos = next
	}
	return start
}
