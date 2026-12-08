package addons

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Runner installs one package into the profile being changed, normally by running `pi install
// <source>` with that profile's environment. It writes its progress to w.
type Runner func(ctx context.Context, source string, w io.Writer) error

// Options say what to change and how.
type Options struct {
	AgentDir string // the profile's agent folder; only its settings.json is checked and restored
	Run      Runner // installs one source
	Now      func() time.Time
	Out      io.Writer // progress; may be nil
}

// Result says what was done.
type Result struct {
	Backup    string   // the copy of settings.json made first; "" when there was none to copy
	Installed []string // the sources installed
}

// SettingsFile is the profile settings file the install is allowed to change.
func SettingsFile(agentDir string) string { return filepath.Join(agentDir, "settings.json") }

// Apply installs the steps one at a time into the profile and keeps its settings safe.
//
// Before anything runs it copies settings.json next to itself. After each install it compares the
// settings with what they were: every key other than "packages" must be unchanged, every package
// that was listed must still be listed exactly as it was, and the only new packages must be the
// ones just installed. If not, the original settings.json is put back and an error says what
// moved. A settings file that is not valid JSON is never touched.
func Apply(ctx context.Context, o Options, steps []Step) (Result, error) {
	var res Result
	todo := Todo(steps)
	if len(todo) == 0 {
		return res, nil
	}
	if o.Run == nil {
		return res, errors.New("no installer given")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	say := func(format string, a ...any) {
		if o.Out != nil {
			fmt.Fprintf(o.Out, format+"\n", a...)
		}
	}
	file := SettingsFile(o.AgentDir)
	original, existed, err := readOptional(file)
	if err != nil {
		return res, err
	}
	mode := os.FileMode(0o600)
	if st, err := os.Stat(file); err == nil {
		mode = st.Mode().Perm()
	}
	if existed {
		if _, err := parse(original); err != nil {
			return res, fmt.Errorf("%s is not valid JSON (%v); fix it first, nothing was changed", file, err)
		}
		res.Backup = fmt.Sprintf("%s.creampi-backup-%s", file, o.Now().UTC().Format("20060102T150405Z"))
		if err := writeFile(res.Backup, original, 0o600); err != nil {
			return res, fmt.Errorf("could not back up %s: %w", file, err)
		}
		say("backup: %s", res.Backup)
	}
	restore := func() {
		if existed {
			_ = writeFile(file, original, mode)
		} else {
			_ = os.Remove(file)
		}
	}

	var added []string
	for _, s := range todo {
		say("installing %s ...", s.Source)
		if err := o.Run(ctx, s.Source, writerOrDiscard(o.Out)); err != nil {
			after, _, _ := readOptional(file)
			if verr := Verify(original, after, o.AgentDir, added); verr != nil {
				restore()
				return res, fmt.Errorf("installing %s failed (%v) and left the settings changed (%v); the original settings were put back", s.Source, err, verr)
			}
			return res, fmt.Errorf("installing %s failed: %w", s.Source, err)
		}
		added = append(added, s.Source)
		after, _, rerr := readOptional(file)
		if rerr != nil {
			restore()
			return res, rerr
		}
		if verr := Verify(original, after, o.AgentDir, added); verr != nil {
			restore()
			return res, fmt.Errorf("installing %s changed more than the packages list (%v); the original settings were put back", s.Source, verr)
		}
		res.Installed = append(res.Installed, s.Source)
	}
	return res, nil
}

// Verify checks that after differs from before only by gaining the packages in added. before and
// after are the contents of a settings.json; an empty slice stands for a missing file. It returns
// nil when that holds, else a short description of the first difference.
func Verify(before, after []byte, agentDir string, added []string) error {
	b, err := parse(before)
	if err != nil {
		return fmt.Errorf("the settings before were not valid JSON: %w", err)
	}
	a, err := parse(after)
	if err != nil {
		return fmt.Errorf("the settings are no longer valid JSON: %w", err)
	}
	keys := map[string]bool{}
	for k := range b {
		keys[k] = true
	}
	for k := range a {
		keys[k] = true
	}
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if k == "packages" {
			continue
		}
		bv, bok := b[k]
		av, aok := a[k]
		switch {
		case bok && !aok:
			return fmt.Errorf("%q was removed", k)
		case !bok && aok:
			return fmt.Errorf("%q was added", k)
		case !reflect.DeepEqual(bv, av):
			return fmt.Errorf("%q was changed", k)
		}
	}
	return verifyPackages(listOf(b["packages"]), listOf(a["packages"]), agentDir, added)
}

func verifyPackages(before, after []any, agentDir string, added []string) error {
	want := map[string]bool{}
	for _, s := range added {
		want[settings.Identity(s, agentDir)] = true
	}
	used := make([]bool, len(after))
	for _, be := range before {
		found := false
		for i, ae := range after {
			if !used[i] && reflect.DeepEqual(be, ae) {
				used[i], found = true, true
				break
			}
		}
		if !found {
			return fmt.Errorf("the package entry %s was removed or changed", describe(be))
		}
	}
	for i, ae := range after {
		if used[i] {
			continue
		}
		id := settings.Identity(sourceOf(ae), agentDir)
		if !want[id] {
			return fmt.Errorf("an unexpected package entry %s appeared", describe(ae))
		}
		delete(want, id)
	}
	return nil
}

func parse(b []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(b)) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("not a JSON object")
	}
	return m, nil
}

func listOf(v any) []any {
	l, _ := v.([]any)
	return l
}

func sourceOf(e any) string {
	switch v := e.(type) {
	case string:
		return v
	case map[string]any:
		s, _ := v["source"].(string)
		return s
	}
	return ""
}

func describe(e any) string {
	if s := sourceOf(e); s != "" {
		return strings.TrimSpace(s)
	}
	b, _ := json.Marshal(e)
	return string(b)
}

func readOptional(path string) (data []byte, existed bool, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

// writeFile replaces path atomically.
func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".creampi-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

func writerOrDiscard(w io.Writer) io.Writer {
	if w == nil {
		return io.Discard
	}
	return w
}
