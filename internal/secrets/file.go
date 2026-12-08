package secrets

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Set is a profile's variables, by name.
type Set map[string]string

// Names lists the variable names, sorted.
func (s Set) Names() []string {
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Warning says why a line of the file was not used. It names the line, never its content.
type Warning struct {
	Line int
	Msg  string
}

func (w Warning) String() string { return fmt.Sprintf("line %d: %s", w.Line, w.Msg) }

// Dir is the folder holding every profile's file, under creampi's state folder.
func Dir(stateDir string) string { return filepath.Join(stateDir, "secrets") }

// Path is the file of the profile with the given key (see profile.Key).
func Path(stateDir, key string) string { return filepath.Join(Dir(stateDir), key+".env") }

const header = "# creampi secrets for this profile: KEY=value, one per line.\n" +
	"# The agent's commands see these as environment variables. Keep this file private (mode 600).\n"

// Parse reads dotenv text: `KEY=value`, an optional `export `, `#` comments, single or double quoted
// values (double quotes honour \n \r \t \" \\), no variable expansion, CRLF and a byte-order mark
// tolerated, `KEY=` meaning the variable is unset. A line that cannot be used is skipped and reported.
func Parse(b []byte) (Set, []Warning) {
	set := Set{}
	var warn []Warning
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), MaxFile+16)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimRight(sc.Text(), "\r")
		name, val, set1, w := parseLine(line)
		switch {
		case w != "":
			warn = append(warn, Warning{n, w})
		case !set1:
		default:
			if err := ValidName(name); err != nil {
				warn = append(warn, Warning{n, "ignored: " + err.Error()})
				continue
			}
			if err := checkValue(val); err != nil && val != "" {
				warn = append(warn, Warning{n, "ignored " + name + ": " + err.Error()})
				continue
			}
			if val == "" {
				delete(set, name)
				continue
			}
			set[name] = val
		}
	}
	return set, warn
}

func checkValue(v string) error {
	if len(v) > MaxValue {
		return fmt.Errorf("the value is longer than %d KB", MaxValue>>10)
	}
	if strings.ContainsRune(v, 0) {
		return errors.New("the value has a NUL byte")
	}
	return nil
}

// parseLine returns the name and value of a line, whether it assigns anything, and a warning when it is malformed.
func parseLine(line string) (name, val string, assigns bool, warn string) {
	t := strings.TrimLeft(line, " \t")
	if t == "" || strings.HasPrefix(t, "#") {
		return "", "", false, ""
	}
	t = strings.TrimPrefix(t, "export ")
	t = strings.TrimLeft(t, " \t")
	eq := strings.IndexByte(t, '=')
	if eq <= 0 {
		return "", "", false, "not a KEY=value line"
	}
	name = strings.TrimRight(t[:eq], " \t")
	if !envName.MatchString(name) {
		return "", "", false, "not a KEY=value line"
	}
	rest := strings.TrimLeft(t[eq+1:], " \t")
	switch {
	case strings.HasPrefix(rest, `"`):
		var b strings.Builder
		i := 1
		for ; i < len(rest); i++ {
			c := rest[i]
			if c == '\\' && i+1 < len(rest) {
				i++
				switch rest[i] {
				case 'n':
					b.WriteByte('\n')
				case 'r':
					b.WriteByte('\r')
				case 't':
					b.WriteByte('\t')
				default:
					b.WriteByte(rest[i])
				}
				continue
			}
			if c == '"' {
				break
			}
			b.WriteByte(c)
		}
		if i >= len(rest) {
			return "", "", false, "a quote is not closed"
		}
		if !trailingOK(rest[i+1:]) {
			return "", "", false, "text after the closing quote"
		}
		return name, b.String(), true, ""
	case strings.HasPrefix(rest, `'`):
		end := strings.IndexByte(rest[1:], '\'')
		if end < 0 {
			return "", "", false, "a quote is not closed"
		}
		if !trailingOK(rest[end+2:]) {
			return "", "", false, "text after the closing quote"
		}
		return name, rest[1 : 1+end], true, ""
	}
	if i := strings.Index(rest, " #"); i >= 0 { // a comment after the value
		rest = rest[:i]
	} else if i := strings.Index(rest, "\t#"); i >= 0 {
		rest = rest[:i]
	}
	return name, strings.TrimRight(rest, " \t"), true, ""
}

func trailingOK(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || strings.HasPrefix(s, "#")
}

// quote writes a value so Parse reads it back unchanged.
func quote(v string) string {
	if v != "" && !strings.ContainsAny(v, " \t#\"'\\$\n\r`") && v == strings.TrimSpace(v) {
		return v
	}
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	return `"` + r.Replace(v) + `"`
}

// Load reads the file at path. A missing file is an empty set. A file over MaxFile is refused.
func Load(path string) (Set, []Warning, error) {
	st, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Set{}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if st.Size() > MaxFile {
		return nil, nil, fmt.Errorf("the secrets file is larger than %d KB", MaxFile>>10)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	set, warn := Parse(b)
	return set, warn, nil
}

// Ensure creates the folder (0700) and, when missing, the file (0600) with a header comment.
// It also repairs a looser mode and reports whether it had to.
func Ensure(path string) (repaired bool, err error) {
	path = realPath(path)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	if st, err := os.Stat(dir); err == nil && st.Mode().Perm() != 0o700 {
		if os.Chmod(dir, 0o700) == nil {
			repaired = true
		}
	}
	st, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return repaired, os.WriteFile(path, []byte(header), 0o600)
	}
	if err != nil {
		return repaired, err
	}
	if st.Mode().Perm() != 0o600 {
		if err := os.Chmod(path, 0o600); err != nil {
			return repaired, err
		}
		repaired = true
	}
	return repaired, nil
}

// Put sets one variable. It re-reads the file first (the user may have saved it a moment ago), changes
// only that variable's line (comments, order and an `export` prefix stay), and writes the whole file
// through a temporary file in the same folder with mode 0600 and a rename. A name the agent or user
// may not set, or a value that is empty, too long or has a NUL, is refused.
func Put(path, name, value string) error {
	if err := ValidRequestName(name); err != nil {
		return err
	}
	if err := ValidValue(value); err != nil {
		return err
	}
	if _, err := Ensure(path); err != nil {
		return err
	}
	path = realPath(path) // a file the user linked into a dotfiles folder stays a link: its target is replaced
	cur, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(cur) > MaxFile {
		return fmt.Errorf("the secrets file is larger than %d KB", MaxFile>>10)
	}
	text := string(cur)
	lines := strings.SplitAfter(text, "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	at := -1
	for i, l := range lines {
		if n, _, ok, w := parseLine(strings.TrimRight(l, "\r\n")); ok && w == "" && n == name {
			at = i // the last assignment is the one in effect
		}
	}
	nl := "\n"
	if at >= 0 {
		prefix := ""
		if t := strings.TrimLeft(lines[at], " \t"); strings.HasPrefix(t, "export ") {
			prefix = "export "
		}
		if strings.HasSuffix(lines[at], "\r\n") {
			nl = "\r\n"
		}
		lines[at] = prefix + name + "=" + quote(value) + nl
	} else {
		if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
			lines[n-1] += "\n"
		}
		lines = append(lines, name+"="+quote(value)+nl)
	}
	out := strings.Join(lines, "")
	if len(out) > MaxFile {
		return fmt.Errorf("the secrets file would be larger than %d KB", MaxFile>>10)
	}
	return writeAtomic(path, []byte(out))
}

// realPath is path with a symbolic link at its end followed, when there is one.
func realPath(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return path
}

func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".secrets-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // a no-op once renamed
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// Overlay returns env with the set's variables laid over it: a variable in the set replaces the same
// one in env. Order of the others is kept.
func Overlay(env []string, set Set) []string {
	if len(set) == 0 {
		return env
	}
	out := make([]string, 0, len(env)+len(set))
	for _, kv := range env {
		if k, _, ok := strings.Cut(kv, "="); ok {
			if _, shadowed := set[k]; shadowed {
				continue
			}
		}
		out = append(out, kv)
	}
	for _, k := range set.Names() {
		out = append(out, k+"="+set[k])
	}
	return out
}
