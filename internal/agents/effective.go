package agents

import (
	"fmt"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Where a field's value comes from.
const (
	FromFile    = "agent file"
	FromUser    = "user override"
	FromProject = "project override"
	FromDefault = "default"
)

// Field is one row of an agent's effective setup.
type Field struct {
	Spec
	Value       string // what the agent runs with
	Source      string // FromFile, FromUser, FromProject or FromDefault
	FileValue   string // what the agent file says, shown when an override replaces it
	Overridden  bool   // an override replaces a different value the file has
	CanOverride bool   // the installed pi-subagents accepts this field in agentOverrides
	Set         bool   // some layer states a value (the file or an override)
}

// Overrides are the per-layer override objects for one agent.
type Overrides struct {
	User, Project map[string]gjson.Result
}

// LoadOverrides reads subagents.agentOverrides.<name> from each layer. The project layer is
// empty for a project that is not trusted.
func LoadOverrides(set *settings.Set, name string) Overrides {
	read := func(l settings.Layer) map[string]gjson.Result {
		r, ok := set.LayerValue(l, settings.Join("subagents.agentOverrides", name))
		if !ok || !r.IsObject() {
			return nil
		}
		m := map[string]gjson.Result{}
		r.ForEach(func(k, v gjson.Result) bool { m[k.String()] = v; return true })
		return m
	}
	return Overrides{User: read(settings.User), Project: func() map[string]gjson.Result {
		if !set.ProjectTrusted() {
			return nil
		}
		return read(settings.Project)
	}()}
}

// overrideText shows an override value the way the window does.
func overrideText(v gjson.Result, k Kind) string {
	switch {
	case v.Type == gjson.False && k != KindBool: // false clears a text, list, number or enum value
		return "cleared"
	case v.IsArray():
		var parts []string
		v.ForEach(func(_, x gjson.Result) bool { parts = append(parts, x.String()); return true })
		if len(parts) == 0 {
			return "none"
		}
		return joinList(parts)
	case v.Type == gjson.True:
		return "true"
	case v.Type == gjson.False:
		return "false"
	}
	return v.String()
}

// fileText is an agent file's value for a field, and whether the file states one.
func fileText(a Agent, sp Spec) (string, bool) {
	e, ok := a.Doc.Find(sp.Key)
	if !ok {
		return "", false
	}
	if sp.Kind == KindList {
		l, _ := a.Doc.List(sp.Key)
		if len(l) == 0 {
			return "none", true // an empty list is an explicit "none"
		}
		return joinList(l), true
	}
	if sp.Kind == KindBlock {
		if len(e.Block) > 0 {
			return fmt.Sprintf("%d lines in the file", len(e.Block)), true
		}
		return e.Value, true
	}
	v, _ := a.Doc.Scalar(sp.Key)
	return v, true
}

// Effective is the agent's setup field by field, with where each value comes from: the project
// override, else the user override, else the file, else the default. version is the installed
// pi-subagents version, which decides which fields an override can change.
func Effective(a Agent, o Overrides, version string) []Field {
	out := make([]Field, 0, len(Specs))
	for _, sp := range Specs {
		f := Field{Spec: sp, CanOverride: CanOverride(version, sp.Key)}
		fv, inFile := fileText(a, sp)
		f.FileValue = fv
		switch {
		case o.Project != nil && has(o.Project, sp.Key):
			f.Value, f.Source, f.Set = overrideText(o.Project[sp.Key], sp.Kind), FromProject, true
		case o.User != nil && has(o.User, sp.Key):
			f.Value, f.Source, f.Set = overrideText(o.User[sp.Key], sp.Kind), FromUser, true
		case inFile:
			f.Value, f.Source, f.Set = fv, FromFile, true
		default:
			f.Value, f.Source = sp.Default, FromDefault
			if f.Value == "" {
				f.Value = "not set"
			}
		}
		if f.Source == FromUser || f.Source == FromProject {
			f.Overridden = inFile && fv != f.Value
		}
		out = append(out, f)
	}
	return out
}

func has(m map[string]gjson.Result, k string) bool { _, ok := m[k]; return ok }

// ModelScope is the model allow-list that applies to an agent: subagents.modelScope's global
// list and the agent's own list. Both must be satisfied for a model to be used.
type ModelScope struct {
	Enforce, Strict bool
	Global, Agent   []string
}

// ScopeFor reads subagents.modelScope. Project settings replace the user's whole object, as
// pi-subagents does.
func ScopeFor(set *settings.Set, name string) ModelScope {
	layer := settings.User
	if _, ok := set.LayerValue(settings.Project, "subagents.modelScope"); ok && set.ProjectTrusted() {
		layer = settings.Project
	}
	var ms ModelScope
	if r, ok := set.LayerValue(layer, "subagents.modelScope.enforce"); ok {
		ms.Enforce = r.Bool()
	}
	if r, ok := set.LayerValue(layer, "subagents.modelScope.strict"); ok {
		ms.Strict = r.Bool()
	}
	ms.Global = stringsAt(set, layer, "subagents.modelScope.allow")
	ms.Agent = stringsAt(set, layer, settings.Join("subagents.modelScope.agents", name, "allow"))
	return ms
}

// Text is the allow-list as one line for the window.
func (m ModelScope) Text() string {
	if len(m.Global) == 0 && len(m.Agent) == 0 {
		if m.Enforce {
			return "enforced, with no list"
		}
		return "any model"
	}
	var parts []string
	if len(m.Global) > 0 {
		parts = append(parts, "all agents: "+joinList(m.Global))
	}
	if len(m.Agent) > 0 {
		parts = append(parts, "this agent: "+joinList(m.Agent))
	}
	s := strings.Join(parts, " · ")
	switch {
	case m.Enforce && m.Strict:
		s += " (enforced, strict)"
	case m.Enforce:
		s += " (enforced)"
	default:
		s += " (warns only)"
	}
	return s
}
