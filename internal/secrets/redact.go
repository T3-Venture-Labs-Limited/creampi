package secrets

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
)

// secretish matches the names whose values are hidden. A variable such as NODE_ENV or REGION is
// configuration, and hiding "production" everywhere would only make output unreadable.
var secretish = regexp.MustCompile(`(?i)(TOKEN|KEY|SECRET|PASSWORD|PASSWD|CREDENTIAL|AUTH|PRIVATE)`)

// MinRedact is the shortest value that is hidden: shorter ones would match ordinary words.
const MinRedact = 8

// Redactor hides secret values in text. The zero value hides nothing.
type Redactor struct {
	pairs []pair // longest value first
}

type pair struct{ value, esc, label string } // esc is value as it appears inside a JSON string

// NewRedactor builds a redactor for the variables of set whose names look like secrets and whose
// values are long enough.
func NewRedactor(set Set) *Redactor {
	r := &Redactor{}
	seen := map[string]bool{}
	for _, name := range set.Names() {
		v := set[name]
		if len(v) < MinRedact || !secretish.MatchString(name) || seen[v] {
			continue
		}
		seen[v] = true
		r.pairs = append(r.pairs, pair{v, jsonEscape(v), "‹" + name + "›"})
	}
	sort.SliceStable(r.pairs, func(i, j int) bool { return len(r.pairs[i].value) > len(r.pairs[j].value) })
	return r
}

// MinReport is the shortest value the bug-report block hides: shorter ones would garble every number and word.
const MinReport = 4

// NewReportRedactor builds the redactor for what a person will paste into a public issue. It hides every value of the set
// that is MinReport characters or longer, whatever its name: a `DATABASE_URL` that holds a password is as secret as a token.
// The chat's redactor (NewRedactor) is looser on purpose, because hiding "production" everywhere would make output unreadable.
func NewReportRedactor(set Set) *Redactor {
	r := &Redactor{}
	seen := map[string]bool{}
	for _, name := range set.Names() {
		v := set[name]
		if len(v) < MinReport || seen[v] {
			continue
		}
		seen[v] = true
		r.pairs = append(r.pairs, pair{v, jsonEscape(v), "‹" + name + "›"})
	}
	sort.SliceStable(r.pairs, func(i, j int) bool { return len(r.pairs[i].value) > len(r.pairs[j].value) })
	return r
}

// Empty reports whether there is nothing to hide.
func (r *Redactor) Empty() bool { return r == nil || len(r.pairs) == 0 }

// Text replaces each secret value in s with ‹NAME›, the longest first.
func (r *Redactor) Text(s string) string {
	if r.Empty() || s == "" {
		return s
	}
	for _, p := range r.pairs {
		if strings.Contains(s, p.value) {
			s = strings.ReplaceAll(s, p.value, p.label)
		}
	}
	return s
}

// Bytes is Text for JSON that Pi sent: a value is found as it is and as it is written inside a JSON string
// (quotes, backslashes and newlines escaped), which is how a multi-line key or a token with a quote appears.
func (r *Redactor) Bytes(b []byte) []byte {
	if r.Empty() || len(b) == 0 {
		return b
	}
	out := b
	for _, p := range r.pairs {
		if bytes.Contains(out, []byte(p.value)) {
			out = bytes.ReplaceAll(out, []byte(p.value), []byte(p.label))
		}
		if p.esc != p.value && bytes.Contains(out, []byte(p.esc)) {
			out = bytes.ReplaceAll(out, []byte(p.esc), []byte(p.label))
		}
	}
	return out
}

func jsonEscape(v string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return v
	}
	s := strings.TrimSuffix(buf.String(), "\n")
	return s[1 : len(s)-1]
}

// Contains reports whether s holds a secret value.
func (r *Redactor) Contains(s string) bool {
	if r.Empty() {
		return false
	}
	for _, p := range r.pairs {
		if strings.Contains(s, p.value) {
			return true
		}
	}
	return false
}
