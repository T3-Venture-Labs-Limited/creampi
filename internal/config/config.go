// Package config reads creampi's own settings file. The full editor and atomic
// writer arrive with the theme work; this only reads what the sidebar and
// notifications need now.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// File is ~/.config/creampi/config.json. A missing file is the defaults.
type File struct {
	Theme         string `json:"theme"`
	ReducedMotion bool   `json:"reducedMotion"`
	Images        string `json:"images"`
	// Notifications is nil when the file does not say, which means on.
	Notifications *bool `json:"notifications"`
	// Mouse is nil when the file does not say, which means on: the wheel scrolls and clicks select.
	Mouse *bool `json:"mouse"`
	// ToolDensity is how much of a tool's output the transcript shows: compact,
	// balanced (the default when empty) or verbose.
	ToolDensity string `json:"toolDensity"`
	// FoldTurns is nil when the file does not say, which means on: a finished turn's
	// tool rows fold into one summary line.
	FoldTurns *bool `json:"foldTurns"`
	// Cursor is how the prompt's cursor looks.
	Cursor CursorConfig `json:"cursor"`
	// Profiles names Pi profiles creampi cannot find by itself (see internal/profile).
	Profiles map[string]ProfileEntry `json:"profiles"`
	// Compact keeps the sidebar hidden and shows the one-line header instead (ctrl+b).
	Compact bool `json:"compact"`
	// Shell holds the settings of the shell service.
	Shell ShellConfig `json:"shell"`
	// ModeLineGlyphs is how the mode line's segments are separated: powerline (the default
	// when empty) draws the arrow glyphs of a patched font, plain draws spaces.
	ModeLineGlyphs string `json:"modeLineGlyphs"`
	// Models says which providers the model picker puts first and which it keeps out of the way.
	Models ModelPolicy `json:"models"`
	// SessionTitles tunes the short names creampi gives new sessions.
	SessionTitles TitleConfig `json:"sessionTitles"`
	// Worktrees tunes the git worktrees creampi creates.
	Worktrees WorktreeConfig `json:"worktrees"`
	// Extensions tunes how creampi treats Pi extensions.
	Extensions ExtensionsConfig `json:"extensions,omitempty"`
	// Open says how files and links the chat points at are opened.
	Open OpenConfig `json:"open,omitempty"`
	// AgentGuide switches creampi's own skill and the short section it adds to the system prompt (both tell the agent it runs
	// in creampi). nil or true is on; false means a session gets neither.
	AgentGuide *bool `json:"agentGuide,omitempty"`
	// Trace is how annotating a Langfuse trace sees the user (see TraceConfig).
	Trace TraceConfig `json:"trace,omitempty"`
	// HealthFile is a JSON file an outside health check writes: its error and warning alerts go to
	// /notifications at start. Empty (the default) reads nothing. A leading ~ is the home folder; a relative path
	// is taken from the home folder.
	HealthFile string `json:"healthFile,omitempty"`
	// Glyphs is the set of icons for kinds of things (a tool's kind, a sidebar section): "unicode" (the
	// default when empty) draws none, "nerd" draws one for each and needs a Nerd Font.
	Glyphs string `json:"glyphs,omitempty"`
	// TerminalProgress shows on the terminal's tab or taskbar entry that the agent is working, waiting for you or
	// stopped on an error (OSC 9;4). nil when the file does not say, which means: on in a terminal known to draw it
	// (see ProgressOn), off elsewhere.
	TerminalProgress *bool `json:"terminalProgress,omitempty"`
}

// ProgressOn says whether the terminal's progress indicator is used. The file's choice wins. Without one it is on
// only where the terminal is known to draw it and nothing sits between creampi and that terminal: Ghostty, WezTerm,
// Windows Terminal and ConEmu, and not inside tmux or screen, which do not pass the sequence on. A terminal that
// does not know the sequence may show it as a notification instead, which is why the rest are off unless asked.
func (f File) ProgressOn(getenv func(string) string) bool {
	if f.TerminalProgress != nil {
		return *f.TerminalProgress
	}
	if getenv("TMUX") != "" || getenv("STY") != "" {
		return false
	}
	switch {
	case getenv("TERM_PROGRAM") == "ghostty", getenv("TERM") == "xterm-ghostty", getenv("GHOSTTY_RESOURCES_DIR") != "":
		return true
	case getenv("TERM_PROGRAM") == "WezTerm", getenv("WT_SESSION") != "", getenv("ConEmuPID") != "":
		return true
	}
	return false
}

// TraceConfig is the setting for annotating traces.
type TraceConfig struct {
	// Annotator is the name the user's scores are saved under, so one person saving again replaces their own score and never another
	// person's. Unset, the first save makes one from the login name and a random suffix and writes it here.
	Annotator string `json:"annotator,omitempty"`
}

// OpenConfig says how `o` opens what the transcript points at.
type OpenConfig struct {
	// URLs is how a link opens: "system" (the default) is the system's browser, "terminal-browser" a pane
	// beside creampi when creampi runs in tmux.
	URLs string `json:"urls,omitempty"`
	// Split is where a pane goes in tmux: "right" (the default) or "down".
	Split string `json:"split,omitempty"`
}

// TerminalBrowser says links should open in a terminal-browser pane.
func (o OpenConfig) TerminalBrowser() bool { return o.URLs == "terminal-browser" }

// Below says panes go under creampi's rather than beside it.
func (o OpenConfig) Below() bool { return o.Split == "down" }

// ExtensionsConfig tunes how creampi treats Pi extensions.
type ExtensionsConfig struct {
	// KeepUI names extensions whose user interface creampi would replace (pi-powerline-footer,
	// pi-tool-display, ...) but whose own commands, statuses and widgets the user wants to keep.
	KeepUI []string `json:"keepUI,omitempty"`
}

// WorktreeConfig tunes new git worktrees. The zero value gives a branch named after the
// worktree, started from the repository's default branch.
type WorktreeConfig struct {
	// BranchPrefix is put before the new branch's name with a slash ("me" makes "me/fix-login").
	// Empty means no prefix.
	BranchPrefix string `json:"branchPrefix"`
	// Base is the start point offered for a new worktree, for example "origin/develop". Empty
	// means the remote's default branch.
	Base string `json:"base"`
}

// TitleConfig tunes session titles. They are on unless Off is set.
type TitleConfig struct {
	Off bool `json:"off"`
	// Model is the model that writes the titles (provider/id). Empty means the session's own.
	Model string `json:"model"`
}

// ModelPolicy tunes the model picker's provider order. Every list is optional: an empty one
// keeps creampi's built-in default, a filled one replaces it.
type ModelPolicy struct {
	// Subscriptions are the providers you pay a subscription for. Their models come first.
	Subscriptions []string `json:"subscriptions"`
	// Fallback are providers to use only for what no subscription offers (listed last, labelled).
	Fallback []string `json:"fallback"`
	// RestrictedTo limits a fallback provider to the model families named for it (a model whose id
	// contains one of them): for example {"opencode-go": ["glm", "kimi"]}.
	RestrictedTo map[string][]string `json:"restrictedTo"`
}

// CursorConfig is the look of the prompt's cursor. The zero value is a blinking
// bar in the theme's cursor colour.
type CursorConfig struct {
	Shape string `json:"shape"` // bar (the default when empty), block or underline
	Blink *bool  `json:"blink"` // nil means on
	Color string `json:"color"` // theme (the default when empty) or terminal
}

// BlinkOn says whether the cursor blinks.
func (c CursorConfig) BlinkOn() bool { return c.Blink == nil || *c.Blink }

// ProfileEntry describes one Pi profile in creampi's config file.
type ProfileEntry struct {
	AgentDir string            `json:"agentDir,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Dir      string            `json:"dir,omitempty"` // the folder it usually starts in
	// Launcher is a script that sets the profile up and starts pi, of any name and anywhere. When it
	// is set, the profile is read by probing it, like a pi-* launcher, and the fields above are unused.
	Launcher string `json:"launcher,omitempty"`
}

// ShellConfig configures shell sessions.
type ShellConfig struct {
	// Agents adds to or replaces the built-in agent CLIs that /spawn and the
	// tool's spawn.agent start, by name.
	Agents map[string]Agent `json:"agents"`
}

// Agent is how to start one agent CLI: the program and its fixed arguments. A
// prompt is appended as the final argument.
type Agent struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// Path is the settings file for this user (honours XDG_CONFIG_HOME).
func Path() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "creampi", "config.json")
}

// Load reads path. A missing file is the defaults, not an error.
func Load(path string) File {
	b, err := os.ReadFile(path)
	if err != nil {
		return File{}
	}
	var f File
	_ = json.Unmarshal(b, &f)
	return f
}

// NotifyOn reports whether desktop notifications are enabled.
func (f File) NotifyOn() bool { return f.Notifications == nil || *f.Notifications }

// FoldOn says whether finished turns fold their tool rows into a summary line.
func (f File) FoldOn() bool { return f.FoldTurns == nil || *f.FoldTurns }

// AgentGuideOn says whether sessions get the creampi skill and prompt section: on unless agentGuide is false.
func (f File) AgentGuideOn() bool { return f.AgentGuide == nil || *f.AgentGuide }

// PowerlineOn says whether the mode line separates its segments with powerline glyphs. They
// are the default; "plain" is for a font that draws them as boxes.
func (f File) PowerlineOn() bool { return f.ModeLineGlyphs != "plain" }

// MouseOn says whether creampi captures the mouse.
func (f File) MouseOn() bool { return f.Mouse == nil || *f.Mouse }

// Save writes the settings atomically: a temp file in the same folder, then a
// rename, mode 0600. Readers never see a half-written file.
func Save(path string, f File) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, b)
}

// SetProfile adds, replaces (e non-nil) or removes (e nil) one entry of the "profiles" object and
// leaves every other key of the file exactly as it is, including keys this build does not know.
// A file that is not a JSON object is refused rather than overwritten.
func SetProfile(path, name string, e *ProfileEntry) error {
	doc := map[string]json.RawMessage{}
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		if err := json.Unmarshal(b, &doc); err != nil {
			return fmt.Errorf("%s is not valid JSON, so it was left alone: %w", path, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	profiles := map[string]json.RawMessage{}
	if raw, ok := doc["profiles"]; ok && string(raw) != "null" {
		if err := json.Unmarshal(raw, &profiles); err != nil {
			return fmt.Errorf("the profiles object in %s is not valid: %w", path, err)
		}
	}
	if e == nil {
		delete(profiles, name)
	} else {
		b, err := json.Marshal(e)
		if err != nil {
			return err
		}
		profiles[name] = b
	}
	raw, err := json.Marshal(profiles)
	if err != nil {
		return err
	}
	doc["profiles"] = raw
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, out)
}

// writeAtomic writes b to path through a temp file and a rename, mode 0600.
func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if err := os.Chmod(name, 0o600); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

// Update loads the file, applies change and saves it, so one setting can be changed without clobbering the
// others. Keys this build does not know (a newer creampi's) are kept as they are; every key this build
// knows is written from its struct.
func Update(path string, change func(*File)) error {
	f := Load(path)
	change(&f)
	doc := map[string]json.RawMessage{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &doc) // not a JSON object: nothing to keep, the file is written afresh
	}
	known := knownKeys()
	for k := range doc {
		if known[k] {
			delete(doc, k)
		}
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	mine := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &mine); err != nil {
		return err
	}
	for k, v := range mine {
		doc[k] = v
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, out)
}

// knownKeys are the keys of the settings file this build reads and writes.
func knownKeys() map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeOf(File{})
	for i := 0; i < t.NumField(); i++ {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
			out[name] = true
		}
	}
	return out
}
