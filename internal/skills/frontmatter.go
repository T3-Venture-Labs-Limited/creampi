// Package skills finds the skills Pi can load, reads their front matter, and
// works out which setting decides each one's state (design S4). Whether a skill
// is actually loaded always comes from Pi; the computed state is only used to
// explain it.
package skills

import (
	"strings"
)

// Meta is the part of a skill's front matter creampi needs.
type Meta struct {
	Name                   string
	Description            string
	DisableModelInvocation bool
	ArgumentHint           string // "argument-hint": what to type after the name
}

// ParseFrontMatter reads the YAML block at the top of a SKILL.md. It handles
// the forms skills use: plain, quoted, and folded or literal block scalars.
// ok is false when there is no front matter block.
func ParseFrontMatter(text string) (Meta, bool) {
	text = strings.TrimPrefix(text, "\ufeff")
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return Meta{}, false
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		return Meta{}, false
	}
	var m Meta
	body := lines[1:end]
	for i := 0; i < len(body); i++ {
		ln := body[i]
		if ln == "" || ln[0] == ' ' || ln[0] == '\t' || ln[0] == '#' {
			continue
		}
		key, val, found := strings.Cut(ln, ":")
		if !found {
			continue
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		if val == ">" || val == "|" || val == ">-" || val == "|-" || val == ">+" || val == "|+" {
			var parts []string
			for i+1 < len(body) && (body[i+1] == "" || body[i+1][0] == ' ' || body[i+1][0] == '\t') {
				i++
				parts = append(parts, strings.TrimSpace(body[i]))
			}
			sep := " "
			if strings.HasPrefix(val, "|") {
				sep = "\n"
			}
			val = strings.TrimSpace(strings.Join(parts, sep))
		} else {
			val = unquote(val)
		}
		switch key {
		case "name":
			m.Name = val
		case "description":
			m.Description = val
		case "argument-hint":
			m.ArgumentHint = val
		case "disable-model-invocation":
			m.DisableModelInvocation = strings.EqualFold(val, "true")
		}
	}
	return m, true
}

func unquote(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			q := s[0]
			inner := s[1 : len(s)-1]
			if q == '\'' {
				return strings.ReplaceAll(inner, "''", "'")
			}
			return strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n").Replace(inner)
		}
	}
	if i := strings.Index(s, " #"); i >= 0 { // a trailing comment
		return strings.TrimSpace(s[:i])
	}
	return s
}

// Tokens estimates what a skill costs in the system prompt: Pi lists its name,
// description and location, and a token is about four characters.
func Tokens(name, description, location string) int {
	return (len([]rune(name)) + len([]rune(description)) + len([]rune(location))) / 4
}
