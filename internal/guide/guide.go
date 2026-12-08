// Package guide writes the `creampi` skill: the text that tells an agent it runs in creampi and how to update, extend and
// report problems the creampi way. The text is written for the build that runs, so every fact in it (the version, the
// issue tracker, the optional extensions) comes from the build.
package guide

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/addons"
)

//go:embed skill.tmpl
var skillTemplate string

// DefaultTracker is the official repository, where bug reports go. A build can set another one.
const DefaultTracker = "T3-Venture-Labs-Limited/creampi"

// BugHeadings are the headings of the repository's bug template that a draft follows, in order. A test checks them against
// .github/ISSUE_TEMPLATE/bug_report.md.
var BugHeadings = []string{"What happened, and what did you expect?", "Steps to reproduce", "`creampi doctor --report` output"}

// MaxSize is the most the skill may weigh: it is read in full whenever the agent chooses it.
const MaxSize = 8 << 10

// Facts are what the text is written from.
type Facts struct {
	Version string
	Commit  string // the commit the build was made from, when known
	Tracker string // owner/repo of the issue tracker; "" means the official repository
	Addons  []addons.Addon
}

func (f Facts) data() map[string]any {
	tracker := strings.Trim(strings.TrimSpace(f.Tracker), "/")
	if tracker == "" {
		tracker = DefaultTracker
	}
	return map[string]any{"Version": f.Version, "Commit": f.Commit, "Tracker": tracker, "Addons": f.Addons, "Headings": BugHeadings}
}

// Skill is the text of SKILL.md for a build.
func Skill(f Facts) (string, error) {
	t, err := template.New("skill").Parse(skillTemplate)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, f.data()); err != nil {
		return "", err
	}
	if b.Len() > MaxSize {
		return "", fmt.Errorf("the creampi skill is %d bytes: over %d", b.Len(), MaxSize)
	}
	return b.String(), nil
}

// Dir is the folder that holds the skill for a version: <data>/skills/<version>/ with the skill's own folder under it, so
// the folder passed to Pi as a skill path holds exactly one skill. A development build and an installed one that run at the
// same time have folders of their own and never overwrite each other's text.
func Dir(dataHome, version string) string {
	return filepath.Join(dataHome, "skills", safeName(version))
}

func safeName(v string) string {
	v = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_', r == '+':
			return r
		}
		return '-'
	}, v)
	if v == "" || strings.HasPrefix(v, ".") {
		return "v" + v
	}
	return v
}

// Write makes the skill for this build and returns the folder to give Pi as a skill path. The folders are 0700 and the
// file 0600. Writing at each start keeps the text equal to the running build.
func Write(dataHome string, f Facts) (string, error) {
	text, err := Skill(f)
	if err != nil {
		return "", err
	}
	root := Dir(dataHome, f.Version)
	skillDir := filepath.Join(root, "creampi")
	if err := os.MkdirAll(skillDir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(skillDir, "SKILL.md")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return root, nil
}

// DataDir is creampi's data folder under a home folder (the one `creampi install` puts the companion in).
func DataDir(home string) string { return filepath.Join(home, ".local", "share", "creampi") }

// Own says whether a skill file is the one creampi wrote: <data>/skills/<version>/creampi/SKILL.md. The Skills window
// uses it, because Pi's settings do not govern a skill an extension supplies, so the user and project switches cannot
// apply to it.
func Own(dataHome, file string) bool {
	if r, err := filepath.EvalSymlinks(file); err == nil {
		file = r
	}
	root := filepath.Join(dataHome, "skills")
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	rel, err := filepath.Rel(root, filepath.Clean(file))
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	return len(parts) == 3 && parts[1] == "creampi" && parts[2] == "SKILL.md"
}
