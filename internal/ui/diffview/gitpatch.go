package diffview

import (
	"strconv"
	"strings"
)

// FileDiff is one file of a git patch, ready to draw.
type FileDiff struct {
	Old, New string // paths without the a/ and b/ prefixes; they differ for a rename
	NewFile  bool
	Deleted  bool
	Renamed  bool
	Binary   bool
	// Note is a remark the caller added to the patch ("# file too large to show").
	Note string
	// Lines are the rows to draw, with a Gap between two hunks.
	Lines []Line
	// Hunks are the indexes in Lines where each hunk begins.
	Hunks          []int
	Added, Removed int
}

// Path is the name to show: the new path, or the old one for a deleted file.
func (f FileDiff) Path() string {
	if f.Deleted || f.New == "" || f.New == "/dev/null" {
		return f.Old
	}
	return f.New
}

// ParseGit reads the output of `git diff` (and of `git diff --no-index`) into files. It copes
// with renames, new, deleted and binary files, mode-only changes, and "\ No newline at end of
// file".
func ParseGit(patch string) []FileDiff {
	var files []FileDiff
	var cur *FileDiff
	oldN, newN := 0, 0
	inHunk := false
	flush := func() {
		if cur != nil {
			files = append(files, *cur)
			cur = nil
		}
	}
	for _, raw := range strings.Split(strings.TrimRight(patch, "\n"), "\n") {
		raw = strings.TrimSuffix(raw, "\r")
		if strings.HasPrefix(raw, "diff --git ") {
			flush()
			o, n := splitGitHeader(strings.TrimPrefix(raw, "diff --git "))
			cur = &FileDiff{Old: o, New: n}
			inHunk = false
			continue
		}
		if cur == nil {
			continue
		}
		if !inHunk {
			switch {
			case strings.HasPrefix(raw, "new file mode"):
				cur.NewFile = true
			case strings.HasPrefix(raw, "deleted file mode"):
				cur.Deleted = true
			case strings.HasPrefix(raw, "rename from "):
				cur.Renamed, cur.Old = true, unquote(strings.TrimPrefix(raw, "rename from "))
			case strings.HasPrefix(raw, "rename to "):
				cur.Renamed, cur.New = true, unquote(strings.TrimPrefix(raw, "rename to "))
			case strings.HasPrefix(raw, "Binary files ") || strings.HasPrefix(raw, "GIT binary patch"):
				cur.Binary = true
			case strings.HasPrefix(raw, "# "):
				cur.Note = strings.TrimPrefix(raw, "# ")
			case strings.HasPrefix(raw, "--- "):
				if p := headerPath(strings.TrimPrefix(raw, "--- "), "a/"); p != "" && p != "/dev/null" {
					cur.Old = p
				}
			case strings.HasPrefix(raw, "+++ "):
				if p := headerPath(strings.TrimPrefix(raw, "+++ "), "b/"); p != "" && p != "/dev/null" {
					cur.New = p
				}
			}
		}
		if strings.HasPrefix(raw, "@@") {
			m := hunkRe.FindStringSubmatch(raw)
			if m == nil {
				continue
			}
			oldN, _ = strconv.Atoi(m[1])
			newN, _ = strconv.Atoi(m[2])
			if len(cur.Hunks) > 0 {
				cur.Hunks = append(cur.Hunks, len(cur.Lines))
				cur.Lines = append(cur.Lines, Line{Sign: Gap, Text: m[3]})
			} else {
				cur.Hunks = append(cur.Hunks, 0)
			}
			inHunk = true
			continue
		}
		if !inHunk {
			continue
		}
		switch {
		case strings.HasPrefix(raw, "+"):
			cur.Lines = append(cur.Lines, Line{Sign: Added, New: strconv.Itoa(newN), Text: Untab(raw[1:])})
			newN++
			cur.Added++
		case strings.HasPrefix(raw, "-"):
			cur.Lines = append(cur.Lines, Line{Sign: Removed, Old: strconv.Itoa(oldN), Text: Untab(raw[1:])})
			oldN++
			cur.Removed++
		case strings.HasPrefix(raw, "\\"):
			cur.Lines = append(cur.Lines, Line{Sign: Note, Text: strings.TrimSpace(strings.TrimPrefix(raw, "\\"))})
		default: // a context line; an empty one is a context line whose space was stripped
			text := ""
			if raw != "" {
				text = raw[1:]
			}
			cur.Lines = append(cur.Lines, Line{Sign: Context, Old: strconv.Itoa(oldN), New: strconv.Itoa(newN), Text: Untab(text)})
			oldN++
			newN++
		}
	}
	flush()
	return files
}

// splitGitHeader splits "a/x b/x" into its two paths. Paths with spaces are ambiguous, so when
// both halves are the same length it splits in the middle, else at the last " b/".
func splitGitHeader(rest string) (string, string) {
	if strings.HasPrefix(rest, `"`) { // quoted names: "a/x y" "b/x y"
		if i := strings.Index(rest, `" "`); i > 0 {
			return unquote(rest[:i+1]), unquote(rest[i+2:])
		}
	}
	if n := len(rest) - 5; n >= 0 && n%2 == 0 && strings.HasPrefix(rest, "a/") {
		half := n / 2
		if rest[2+half:5+half] == " b/" && rest[2:2+half] == rest[5+half:] {
			return rest[2 : 2+half], rest[5+half:]
		}
	}
	if i := strings.LastIndex(rest, " b/"); i > 0 {
		return strings.TrimPrefix(rest[:i], "a/"), rest[i+3:]
	}
	return strings.TrimPrefix(rest, "a/"), strings.TrimPrefix(rest, "a/")
}

func headerPath(s, prefix string) string {
	s = strings.TrimSpace(strings.SplitN(s, "\t", 2)[0])
	s = unquote(s)
	return strings.TrimPrefix(s, prefix)
}

func unquote(s string) string {
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			return strings.TrimPrefix(strings.TrimPrefix(u, "a/"), "b/")
		}
	}
	return s
}
