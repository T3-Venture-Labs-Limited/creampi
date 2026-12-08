package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// ---- overrides ----

// ValidateOverride checks a value against what pi-subagents accepts for an override field,
// because a wrong type makes pi-subagents throw while it reads the settings, which would
// break every subagent run in that scope. Accepted Go values: string, bool, []string, and
// the boolean false to clear a text, list or enum value.
func ValidateOverride(version, field string, v any) error {
	if !CanOverride(version, field) {
		return fmt.Errorf("pi-subagents %s does not accept %q as an override: it is edited in the agent file", orVersion(version), field)
	}
	isFalse := v == false
	str, isStr := v.(string)
	list, isList := v.([]string)
	_, isBool := v.(bool)
	bad := func(want string) error { return fmt.Errorf("%s must be %s", field, want) }
	switch field {
	case "description":
		if !isStr || strings.TrimSpace(str) == "" {
			return bad("a non-empty string")
		}
	case "model", "thinking", "defaultProvider":
		if !(isStr && strings.TrimSpace(str) != "") && !isFalse {
			return bad("a non-empty string, or false to clear it")
		}
	case "output":
		if !(isStr && strings.TrimSpace(str) != "") && !isFalse {
			return bad("a non-empty string, or false to clear it")
		}
	case "systemPrompt":
		if !isStr {
			return bad("a string")
		}
	case "fast", "inheritProjectContext", "inheritGlobalContext", "inheritSkills", "disabled", "allowNestedSubagents", "advertise":
		if !isBool {
			return bad("true or false")
		}
	case "systemPromptMode":
		if str != "append" && str != "replace" {
			return bad(`"append" or "replace"`)
		}
	case "defaultContext":
		if str != "fresh" && str != "fork" && !isFalse {
			return bad(`"fresh", "fork", or false`)
		}
	case "acceptanceRole":
		if str != "read-only" && str != "writer" && !isFalse {
			return bad(`"read-only", "writer", or false`)
		}
	case "outputMode":
		if str != "inline" && str != "file-only" {
			return bad(`"inline" or "file-only"`)
		}
	case "tools":
		if !isList && !isFalse && str != "inherit" {
			return bad(`a list, "inherit", or false`)
		}
	case "defaultReads", "skills", "excludeTools", "extensions", "subagentOnlyExtensions", "mutationTools", "allowedAgents":
		if !isList && !isFalse {
			return bad("a list, or false to clear it")
		}
	default:
		return fmt.Errorf("%q cannot be edited here: change it in settings.json", field)
	}
	for _, item := range list {
		if strings.TrimSpace(item) == "" {
			return fmt.Errorf("%s has an empty item", field)
		}
	}
	return nil
}

func orVersion(v string) string {
	if v == "" {
		return "(version unknown)"
	}
	return v
}

// OverrideEdit is the settings edit that sets one override field for an agent at a layer. The
// agent's name is escaped, so "code-analysis.scout" stays one key.
func OverrideEdit(version string, layer settings.Layer, name, field string, v any) (settings.Edit, error) {
	if err := ValidateOverride(version, field, v); err != nil {
		return settings.Edit{}, err
	}
	return settings.Edit{Layer: layer, Key: settings.Join("subagents.agentOverrides", name, field), Value: v}, nil
}

// ClearOverrideEdit removes one override field at a layer, so the agent file's value shows again.
func ClearOverrideEdit(layer settings.Layer, name, field string) settings.Edit {
	return settings.Edit{Layer: layer, Key: settings.Join("subagents.agentOverrides", name, field), Delete: true}
}

// ResetEdit removes every override an agent has at a layer: reset to what the file says.
func ResetEdit(layer settings.Layer, name string) settings.Edit {
	return settings.Edit{Layer: layer, Key: settings.Join("subagents.agentOverrides", name), Delete: true}
}

// ---- frontmatter ----

// FMEdit changes one key of an agent file's frontmatter.
type FMEdit struct {
	Key    string
	Delete bool
	Text   string   // a single-line value, used when List is nil
	List   []string // a list value; an empty non-nil list writes the key empty (an explicit "none")
}

func needsQuotes(s string) bool {
	return s == "" || strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") || strings.Contains(s, ": ") || strings.Contains(s, " #") ||
		strings.HasPrefix(s, "#") || strings.HasPrefix(s, "- ") || strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{") || strings.HasPrefix(s, "\"") || strings.HasPrefix(s, "'")
}

func scalarLine(key, v string) string {
	if strings.ContainsAny(v, "\n\r") {
		v = strings.Join(strings.Fields(v), " ")
	}
	if needsQuotes(v) && v != "" {
		return key + ": \"" + strings.ReplaceAll(strings.ReplaceAll(v, `\`, `\\`), `"`, `\"`) + `"`
	}
	if v == "" {
		return key + ":"
	}
	return key + ": " + v
}

// EditFrontmatter changes the frontmatter of an agent file's text, leaving every other line
// (other keys, comments, the closing rule and the whole prompt) byte for byte as it was. A key
// that is absent is added before the closing rule; a list keeps the style the key already had
// (one "- item" per line, or comma-separated).
func EditFrontmatter(text string, edits []FMEdit) (string, error) {
	doc := ParseDoc(text)
	if doc.Open < 0 {
		return "", errors.New("the file has no frontmatter block to edit")
	}
	crlf := doc.CRLF
	for _, e := range edits {
		doc = ParseDoc(strings.Join(doc.Lines, "\n"))
		cur, exists := doc.Find(e.Key)
		var repl []string
		if !e.Delete {
			switch {
			case e.List != nil && len(e.List) == 0:
				repl = []string{e.Key + ":"}
			case e.List != nil && exists && len(cur.Block) > 0 && strings.HasPrefix(strings.TrimSpace(cur.Block[0]), "-"):
				indent := cur.Block[0][:len(cur.Block[0])-len(strings.TrimLeft(cur.Block[0], " \t"))]
				repl = []string{e.Key + ":"}
				for _, it := range e.List {
					repl = append(repl, indent+"- "+it)
				}
			case e.List != nil:
				repl = []string{e.Key + ": " + strings.Join(e.List, ", ")}
			default:
				repl = []string{scalarLine(e.Key, e.Text)}
			}
		}
		lines := doc.Lines
		switch {
		case exists:
			lines = append(append(append([]string(nil), lines[:cur.First]...), repl...), lines[cur.End:]...)
		case e.Delete:
			// nothing to remove
		default:
			at := doc.Close
			lines = append(append(append([]string(nil), lines[:at]...), repl...), lines[at:]...)
		}
		doc.Lines = lines
	}
	out := strings.Join(doc.Lines, "\n")
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return out, nil
}

// ErrChangedOnDisk is returned when a file changed after it was read.
var ErrChangedOnDisk = errors.New("the file changed on disk since it was read")

// WriteAgentFile replaces an agent file's text with next, after checking that the file still
// holds prev (what the edit was made from). It writes atomically and keeps the file's mode.
func WriteAgentFile(path, prev, next string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if string(b) != prev {
		return ErrChangedOnDisk
	}
	return settings.WriteFileAtomic(path, []byte(next))
}

// ---- eject, create, delete ----

// Dirs are the agent folders a scope writes to.
type Dirs struct {
	User, Project string // <agentDir>/agents and <project>/.pi/agents; Project is "" when the project is not trusted
}

// DirsFor reads them from the settings set.
func DirsFor(set *settings.Set) Dirs {
	d := Dirs{User: filepath.Join(set.AgentDir, "agents")}
	if set.ProjectTrusted() && set.ProjectDir != "" {
		d.Project = filepath.Join(set.ProjectDir, ".pi", "agents")
	}
	return d
}

func (d Dirs) forScope(l settings.Layer) (string, error) {
	switch l {
	case settings.User:
		return d.User, nil
	case settings.Project:
		if d.Project == "" {
			return "", errors.New("project scope needs a trusted project")
		}
		return d.Project, nil
	}
	return "", errors.New("agents are saved at user or project scope")
}

// Eject copies a builtin or package agent file, byte for byte, into the user or project agent
// folder, where it shadows the original and can be edited. It refuses to overwrite.
func Eject(a Agent, scope settings.Layer, d Dirs) (string, error) {
	if a.Source != "builtin" && a.Source != "package" {
		return "", errors.New("only a builtin or package agent is ejected: the others are already files you own")
	}
	dir, err := d.forScope(scope)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(a.File)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, filepath.Base(a.File))
	if _, err := os.Stat(dest); err == nil {
		return "", fmt.Errorf("%s already exists", dest)
	}
	return dest, settings.WriteFileAtomic(dest, b)
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ValidName reports whether name can be a new agent's file name.
func ValidName(name string) error {
	if !nameRe.MatchString(name) {
		return errors.New("the name must be lowercase letters, digits and hyphens")
	}
	return nil
}

// NewAgent is what Create writes.
type NewAgent struct {
	Name, Description, Model string
	Tools                    []string
	Prompt                   string
}

// Create writes a new agent file in the scope's folder and returns its path. The name is
// lowercase words joined by hyphens; an existing file is never overwritten.
func Create(n NewAgent, scope settings.Layer, d Dirs) (string, error) {
	name := strings.ToLower(strings.TrimSpace(n.Name))
	if !nameRe.MatchString(name) {
		return "", errors.New("the name must be lowercase letters, digits and hyphens")
	}
	if strings.TrimSpace(n.Description) == "" {
		return "", errors.New("an agent needs a description: the model reads it to choose")
	}
	dir, err := d.forScope(scope)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name+".md")
	if _, err := os.Stat(path); err == nil {
		return "", fmt.Errorf("%s already exists", path)
	}
	var sb strings.Builder
	sb.WriteString("---\n" + scalarLine("name", name) + "\n" + scalarLine("description", n.Description) + "\n")
	if m := strings.TrimSpace(n.Model); m != "" {
		sb.WriteString(scalarLine("model", m) + "\n")
	}
	if len(n.Tools) > 0 {
		sb.WriteString("tools: " + strings.Join(n.Tools, ", ") + "\n")
	}
	sb.WriteString("---\n" + strings.TrimSpace(n.Prompt) + "\n")
	return path, settings.WriteFileAtomic(path, []byte(sb.String()))
}

// Delete removes a user or project agent file. It refuses anything outside the two agent
// folders, and builtin and package agents.
func Delete(a Agent, d Dirs) error {
	if a.Source != "user" && a.Source != "project" {
		return errors.New("only your own agent files can be deleted")
	}
	real := realPath(a.File)
	for _, root := range []string{d.User, d.Project} {
		if root == "" {
			continue
		}
		if rel, err := filepath.Rel(realPath(root), real); err == nil && !strings.HasPrefix(rel, "..") && rel != "." {
			return os.Remove(a.File)
		}
	}
	return errors.New("that file is outside the agent folders: not deleting it")
}
