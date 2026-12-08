package settings

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
)

// Hidden is what stands in for a secret value everywhere creampi shows one.
const Hidden = "••• (set)"

var secretKey = regexp.MustCompile(`(?i)token|key|secret|password|auth|credential`)

// SecretKey reports whether a key name looks like it holds a secret.
func SecretKey(name string) bool { return secretKey.MatchString(name) }

// secretPath reports whether a value at this path of keys must be hidden:
// a secret-looking key anywhere on the path, or anything under headers or env.
func secretPath(path []string) bool {
	for _, k := range path {
		if SecretKey(k) {
			return true
		}
		switch strings.ToLower(k) {
		case "headers", "env", "environment":
			return true
		}
	}
	return false
}

// secretString reports whether a string value looks like a secret by itself:
// an environment reference, a command, or a URL with credentials.
func secretString(s string) bool { return secretStringIn(s, false) }

// secretStringIn is secretString; inPatterns says the value sits in a list of
// path patterns (skills, extensions, packages…), where a leading "!" means
// "exclude" and not "run this command".
func secretStringIn(s string, inPatterns bool) bool {
	if strings.Contains(s, "${") || (!inPatterns && strings.HasPrefix(s, "!")) {
		return true
	}
	if i := strings.Index(s, "://"); i > 0 {
		if u, err := url.Parse(s); err == nil && u.User != nil {
			return true
		}
	}
	return false
}

// RedactJSON returns the document pretty-printed with every secret value
// replaced by Hidden. Structure and non-secret values are kept. Invalid JSON is
// an error: nothing is shown.
func RedactJSON(raw []byte) ([]byte, error) { return redactJSON(raw, false) }

func redactJSON(raw []byte, inPatterns bool) ([]byte, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	out := redactAny(v, nil, inPatterns)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func redactAny(v any, path []string, inPatterns bool) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			p := append(append([]string(nil), path...), k)
			if secretPath(p) {
				out[k] = hideAll(val)
				continue
			}
			out[k] = redactAny(val, p, inPatterns)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = redactAny(val, path, inPatterns)
		}
		return out
	case string:
		if secretStringIn(x, inPatterns) {
			return Hidden
		}
	}
	return v
}

// patternKeys are the settings whose list entries are path patterns.
var patternKeys = map[string]bool{"skills": true, "extensions": true, "prompts": true, "themes": true, "packages": true, "enabledModels": true}

func isPatternKey(key string) bool {
	first, _, _ := strings.Cut(key, ".")
	return patternKeys[first]
}

// hideAll replaces every leaf below a secret key; the shape stays visible.
func hideAll(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = hideAll(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = hideAll(val)
		}
		return out
	case nil:
		return nil
	}
	return Hidden
}

// DisplayValue renders a value for a row or a preview: JSON text, with secret
// values replaced. key is the dotted settings key it was read from.
func DisplayValue(key string, v gjson.Result) string {
	if !v.Exists() {
		return "(unset)"
	}
	if SpecFor(key).Secret {
		return Hidden
	}
	// A key that looks like it holds a secret hides a string, an object or a list;
	// a number or a switch is not one (compaction.reserveTokens is a count of tokens).
	if secretPath(Segments(key)) && (v.Type == gjson.String || v.IsObject() || v.IsArray()) {
		return Hidden
	}
	pat := isPatternKey(key)
	if v.Type == gjson.String {
		if secretStringIn(v.String(), pat) {
			return Hidden
		}
		return v.String()
	}
	if v.IsObject() || v.IsArray() {
		if b, err := redactJSON([]byte(v.Raw), pat); err == nil {
			return strings.TrimSpace(compact(b))
		}
		return Hidden
	}
	return v.Raw
}

func compact(b []byte) string {
	var out bytes.Buffer
	if err := json.Compact(&out, b); err != nil {
		return string(b)
	}
	return out.String()
}
