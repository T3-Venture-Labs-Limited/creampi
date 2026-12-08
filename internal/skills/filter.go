package skills

import (
	"path/filepath"
	"regexp"
	"strings"
)

// globToRegexp turns a skill path glob into a regexp: ** crosses folders, *
// and ? stay inside one folder name. Matching ignores case, as Pi's globs do.
func globToRegexp(g string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("(?i)^")
	for i := 0; i < len(g); i++ {
		switch c := g[i]; c {
		case '*':
			if i+1 < len(g) && g[i+1] == '*' {
				i++
				if i+1 < len(g) && g[i+1] == '/' { // "**/" is any number of folders, even none
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func norm(p string) string {
	p = filepath.ToSlash(filepath.Clean(strings.TrimPrefix(p, "./")))
	return strings.TrimSuffix(p, "/")
}

// candidates are the spellings of a skill's path an entry may use: its SKILL.md
// or its folder, relative to the entry's base or absolute, or just the folder's
// own name (so `!hyperframes-*` and `-figma` name skills wherever they live).
func candidates(file, base string) []string {
	dir := filepath.Dir(file)
	out := []string{norm(file), norm(dir), filepath.Base(dir)}
	if base != "" {
		if r, err := filepath.Rel(base, file); err == nil {
			out = append(out, norm(r))
		}
		if r, err := filepath.Rel(base, dir); err == nil {
			out = append(out, norm(r))
		}
	}
	return out
}

// entryMatches reports whether one filter entry body (no +, - or ! prefix)
// names the skill, by exact path or, with wildcards, by glob.
func entryMatches(body, file, base string) bool {
	body = norm(body)
	wild := strings.ContainsAny(body, "*?")
	var re *regexp.Regexp
	if wild {
		re = globToRegexp(body)
	}
	for _, c := range candidates(file, base) {
		if wild && re.MatchString(c) {
			return true
		}
		if !wild && strings.EqualFold(c, body) {
			return true
		}
	}
	return false
}

// Verdict is the result of running one filter list over one skill.
type Verdict struct {
	Matched bool // some entry named the skill
	Enabled bool
}

// ApplyPackageFilter runs a package's skills filter for a skill found at file
// (in the package rooted at base). A nil filter allows everything; [] allows
// nothing; plain entries select the allowed set; !glob and -path remove; +path
// adds. With only !, + and - entries the starting set is everything.
func ApplyPackageFilter(filter []string, set bool, file, base string) Verdict {
	if !set {
		return Verdict{Enabled: true}
	}
	if len(filter) == 0 {
		return Verdict{Matched: true, Enabled: false}
	}
	hasPlain := false
	for _, e := range filter {
		if !strings.HasPrefix(e, "!") && !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
			hasPlain = true
		}
	}
	v := Verdict{Enabled: !hasPlain}
	for _, e := range filter {
		switch {
		case strings.HasPrefix(e, "!"):
			if entryMatches(e[1:], file, base) {
				v.Matched, v.Enabled = true, false
			}
		case strings.HasPrefix(e, "-"):
			if entryMatches(e[1:], file, base) {
				v.Matched, v.Enabled = true, false
			}
		case strings.HasPrefix(e, "+"):
			if entryMatches(e[1:], file, base) {
				v.Matched, v.Enabled = true, true
			}
		default:
			if entryMatches(e, file, base) {
				v.Matched, v.Enabled = true, true
			}
		}
	}
	if hasPlain && !v.Matched {
		v.Matched = true // plain entries select the allowed set: everything else is out
	}
	return v
}

// ApplySettingsFilter runs the !, + and - entries of a top-level `skills`
// array. Plain entries there add locations and do not filter.
func ApplySettingsFilter(entries []string, enabled bool, file, base string) Verdict {
	v := Verdict{Enabled: enabled}
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e, "!"), strings.HasPrefix(e, "-"):
			if entryMatches(e[1:], file, base) {
				v.Matched, v.Enabled = true, false
			}
		case strings.HasPrefix(e, "+"):
			if entryMatches(e[1:], file, base) {
				v.Matched, v.Enabled = true, true
			}
		}
	}
	return v
}

// ApplyDeltaFilter runs a project package entry that has autoload:false over the
// state the user's entry left. Measured against real Pi 1.3.0: here a plain
// entry or +path turns a skill on, -path and !glob turn it off, and an empty
// list changes nothing (unlike a package's own "[]", which means none).
func ApplyDeltaFilter(entries []string, enabled bool, file, base string) Verdict {
	v := Verdict{Enabled: enabled}
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e, "!"), strings.HasPrefix(e, "-"):
			if entryMatches(e[1:], file, base) {
				v.Matched, v.Enabled = true, false
			}
		case strings.HasPrefix(e, "+"):
			if entryMatches(e[1:], file, base) {
				v.Matched, v.Enabled = true, true
			}
		default:
			if entryMatches(e, file, base) {
				v.Matched, v.Enabled = true, true
			}
		}
	}
	return v
}
