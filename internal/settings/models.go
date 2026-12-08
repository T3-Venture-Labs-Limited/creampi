package settings

import (
	"regexp"
	"sort"
	"strings"

	"github.com/sahilm/fuzzy"
)

// Model is the part of a model the pattern preview needs.
type Model struct {
	Provider string
	ID       string
	Name     string
}

// Ref is "provider/id".
func (m Model) Ref() string { return m.Provider + "/" + m.ID }

// Match is one model a pattern selects and how it matched.
type Match struct {
	Model Model
	How   string // exact, glob or fuzzy
}

// SplitThinking separates an optional ":<level>" suffix from a pattern.
func SplitThinking(pattern string) (base, level string) {
	i := strings.LastIndex(pattern, ":")
	if i < 0 {
		return pattern, ""
	}
	for _, l := range thinking {
		if pattern[i+1:] == l {
			return pattern[:i], l
		}
	}
	return pattern, ""
}

func globRegexp(g string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("(?i)^")
	for _, r := range g {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// MatchModels returns the available models a `--models` style pattern selects,
// in the order of the list. Pi accepts exact ids, case-insensitive globs and
// fuzzy matches, each with an optional :thinking suffix. Exact and glob matches
// are reproduced here; a pattern with neither is matched fuzzily, which is an
// approximation of Pi's own fuzzy search and is labelled as such.
func MatchModels(pattern string, available []Model) []Match {
	base, _ := SplitThinking(strings.TrimSpace(pattern))
	if base == "" {
		return nil
	}
	var out []Match
	lower := strings.ToLower(base)
	if strings.ContainsAny(base, "*?") {
		re := globRegexp(base)
		for _, m := range available {
			if re.MatchString(m.Ref()) || re.MatchString(m.ID) {
				out = append(out, Match{m, "glob"})
			}
		}
		return out
	}
	for _, m := range available {
		if strings.ToLower(m.Ref()) == lower || strings.ToLower(m.ID) == lower {
			out = append(out, Match{m, "exact"})
		}
	}
	if len(out) > 0 {
		return out
	}
	refs := make([]string, len(available))
	for i, m := range available {
		refs[i] = m.Ref() + " " + m.Name
	}
	found := fuzzy.Find(base, refs)
	sort.SliceStable(found, func(i, j int) bool { return found[i].Index < found[j].Index })
	for _, f := range found {
		out = append(out, Match{available[f.Index], "fuzzy"})
	}
	return out
}

// ThinkingLevels are the levels Pi accepts.
func ThinkingLevels() []string { return append([]string(nil), thinking...) }
