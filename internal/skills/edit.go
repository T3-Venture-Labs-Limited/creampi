package skills

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Want is what a layer should say about one skill.
type Want string

const (
	On      Want = "on"
	Off     Want = "off"
	Inherit Want = "inherit" // the layer says nothing: the layers below decide
)

// LayerSays reports what one layer's own filters say about a skill: on, off, or
// inherit (no entry names it).
func LayerSays(set *settings.Set, o Options, s Skill, layer settings.Layer) Want {
	return LayerSaysKind(set, o, s, "skills", layer)
}

// LayerSaysKind is LayerSays for a package's "extensions" or "skills" filter.
func LayerSaysKind(set *settings.Set, o Options, s Skill, kind string, layer settings.Layer) Want {
	if s.Origin.Kind == "package" {
		for _, ep := range set.EffectivePackages() {
			if ep.Identity != s.Origin.Package {
				continue
			}
			var pk *settings.Package
			if layer == settings.User {
				pk = ep.User
			} else {
				pk = ep.Project
			}
			if pk == nil {
				return Inherit
			}
			f, ok := pk.Filter(kind)
			if !ok {
				return Inherit
			}
			var v Verdict
			if layer == settings.Project && pk.Autoload == false {
				v = ApplyDeltaFilter(f, true, s.File, s.Origin.Base)
			} else {
				v = ApplyPackageFilter(f, ok, s.File, s.Origin.Base)
			}
			return fromVerdict(v)
		}
		return Inherit
	}
	return fromVerdict(ApplySettingsFilter(topLevel(set, layer), true, s.File, layerBase(set, o, layer)))
}

func fromVerdict(v Verdict) Want {
	switch {
	case !v.Matched:
		return Inherit
	case v.Enabled:
		return On
	}
	return Off
}

func topLevel(set *settings.Set, layer settings.Layer) []string {
	var out []string
	for _, e := range set.Resources("skills") {
		if e.Source.Layer == layer {
			out = append(out, e.Value)
		}
	}
	return out
}

func layerBase(set *settings.Set, o Options, layer settings.Layer) string {
	if layer == settings.Project {
		return filepath.Join(o.Cwd, ".pi")
	}
	return set.AgentDir
}

// relFor is the spelling of a skill's path used in filter entries: relative to
// the package (or to the layer's base for plain skills), else absolute.
func relFor(s Skill, base string) string {
	r, err := filepath.Rel(base, s.File)
	if err != nil || strings.HasPrefix(r, "..") {
		return filepath.ToSlash(s.File)
	}
	return filepath.ToSlash(r)
}

// exactNames reports whether an entry names the skill exactly (no wildcard).
func exactNames(entry string, s Skill, base string) bool {
	body := strings.TrimLeft(entry, "!+-")
	if strings.ContainsAny(body, "*?") {
		return false
	}
	return entryMatches(body, s.File, base)
}

// dropExact removes entries (with or without a +, - prefix) that name the skill
// exactly, keeping everything else in order.
func dropExact(list []string, s Skill, base string) []string {
	out := []string{}
	for _, e := range list {
		if !exactNames(e, s, base) {
			out = append(out, e)
		}
	}
	return out
}

// packageList computes a package skills filter that makes want true for s.
// have says whether the filter exists (omitted means everything).
func packageList(list []string, have bool, s Skill, want Want, delta bool) ([]string, bool) {
	rel := relFor(s, s.Origin.Base)
	base := s.Origin.Base
	cleaned := dropExact(list, s, base)
	switch want {
	case Inherit:
		if len(cleaned) == 0 && (delta || len(list) > 0) {
			return nil, false // nothing left of ours: omit the filter
		}
		if !have {
			return nil, false
		}
		return cleaned, true
	case Off:
		if !have || delta {
			return append(cleaned, "-"+rel), true
		}
		if len(list) == 0 { // already none
			return []string{}, true
		}
		if onlyAdjust(list) {
			return append(cleaned, "-"+rel), true
		}
		// Plain includes select the set, so leaving this one out turns it off. But
		// if it was the last plain include, a list of only +, - and ! entries would
		// mean "everything": keep the selecting meaning by turning the remaining
		// +path entries into plain ones (and "[]" when nothing is left).
		plain := 0
		for _, e := range cleaned {
			if !strings.HasPrefix(e, "!") && !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
				plain++
			}
		}
		if plain > 0 {
			return cleaned, true
		}
		var out []string
		for _, e := range cleaned {
			if strings.HasPrefix(e, "+") {
				out = append(out, e[1:])
			} else {
				out = append(out, e)
			}
		}
		if len(out) == 0 {
			return []string{}, true
		}
		return out, true
	default: // On
		if delta { // a project delta always names what it turns on
			return append(cleaned, "+"+rel), true
		}
		if !have { // no filter: everything the package declares is already on
			return nil, false
		}
		if len(list) == 0 { // none: this skill alone
			return []string{rel}, true
		}
		if onlyAdjust(list) {
			return append(cleaned, "+"+rel), true
		}
		return append(cleaned, rel), true
	}
}

func onlyAdjust(f []string) bool {
	for _, e := range f {
		if !strings.HasPrefix(e, "!") && !strings.HasPrefix(e, "+") && !strings.HasPrefix(e, "-") {
			return false
		}
	}
	return len(f) > 0
}

// Plan computes the settings edits that make a layer say want about a skill. It
// checks its own result with the same filter logic Pi's is modelled on and
// refuses (with a reason) anything it cannot express exactly. It writes
// nothing.
func Plan(set *settings.Set, o Options, s Skill, layer settings.Layer, want Want) ([]settings.Edit, error) {
	edits, err := plan(set, o, s, layer, want)
	if err != nil || len(edits) == 0 {
		return edits, err
	}
	// Judge the result by reading it back: apply the edits in memory, discover
	// again, and refuse any plan that changes a skill other than the one asked
	// about, or does not make the layer say what was asked.
	sim, err := set.Simulate(edits)
	if err != nil {
		return nil, err
	}
	o2 := o
	o2.Set = sim
	before, after := Discover(o), Discover(o2)
	state := map[string]bool{}
	for _, b := range before.Skills {
		state[b.File] = b.Enabled
	}
	for _, a := range after.Skills {
		if a.File == s.File {
			got := LayerSays(sim, o2, a, layer)
			// "on" with no entry at all is right when nothing below turns it off
			ok := got == want || (want == On && got == Inherit && a.Enabled)
			if !ok {
				return nil, fmt.Errorf("the filter for %s would say %q at %s scope instead of %q", s.Name, got, layer, want)
			}
			continue
		}
		if was, ok := state[a.File]; ok && was != a.Enabled {
			return nil, fmt.Errorf("that change would also switch %s %s: refusing", a.Name, map[bool]string{true: "on", false: "off"}[a.Enabled])
		}
	}
	return edits, nil
}

func plan(set *settings.Set, o Options, s Skill, layer settings.Layer, want Want) ([]settings.Edit, error) {
	if layer != settings.User && layer != settings.Project {
		return nil, fmt.Errorf("skills are saved at user or project scope")
	}
	if layer == settings.Project && !set.ProjectTrusted() {
		return nil, fmt.Errorf("the project is not trusted: project scope is not available")
	}
	if s.Origin.Kind == "package" {
		return planPackage(set, s, "skills", layer, want)
	}
	base := layerBase(set, o, layer)
	cur := topLevel(set, layer)
	next := dropExact(cur, s, base)
	rel := relFor(s, base)
	switch want {
	case Off:
		next = append(next, "-"+rel)
	case On:
		next = append(next, "+"+rel)
	}
	if got := fromVerdict(ApplySettingsFilter(next, true, s.File, base)); got != want {
		return nil, fmt.Errorf("a filter for %s cannot say %q here (it would say %q)", s.Name, want, got)
	}
	if len(next) == 0 {
		return []settings.Edit{{Layer: layer, Key: "skills", Delete: true}}, nil
	}
	return []settings.Edit{{Layer: layer, Key: "skills", Value: next}}, nil
}

func planPackage(set *settings.Set, s Skill, kind string, layer settings.Layer, want Want) ([]settings.Edit, error) {
	var ep *settings.EffectivePackage
	for _, e := range set.EffectivePackages() {
		e := e
		if e.Identity == s.Origin.Package {
			ep = &e
		}
	}
	if ep == nil {
		return nil, fmt.Errorf("package %s is not in the settings", s.Origin.Package)
	}
	var mine *settings.Package
	if layer == settings.User {
		mine = ep.User
	} else {
		mine = ep.Project
	}
	if mine == nil {
		if layer == settings.User {
			return nil, fmt.Errorf("package %s is only configured for this project: use project scope", s.Origin.Package)
		}
		// a project delta over the user's entry: it never replaces it
		if want == Inherit {
			return nil, nil
		}
		list, _ := packageList(nil, false, s, want, true)
		entry := map[string]any{"source": ep.User.Source, "autoload": false, kind: list}
		if got := fromVerdict(ApplyDeltaFilter(list, true, s.File, s.Origin.Base)); got != want {
			return nil, fmt.Errorf("cannot express %q for %s", want, s.Name)
		}
		return []settings.Edit{{Layer: layer, Key: "packages.-1", Value: entry}}, nil
	}
	delta := layer == settings.Project && !mine.Autoload
	cur, have := mine.Filter(kind)
	next, keep := packageList(cur, have, s, want, delta)
	// check the result as the layer would read it
	var v Verdict
	switch {
	case !keep:
		v = Verdict{}
	case delta:
		v = ApplyDeltaFilter(next, true, s.File, s.Origin.Base)
	default:
		v = ApplyPackageFilter(next, true, s.File, s.Origin.Base)
	}
	// "no filter" says nothing, which is exactly right for turning a skill on in a
	// package that has no filter (or for taking our entry back out)
	if got := fromVerdict(v); got != want && !(!keep && (want == On || want == Inherit)) {
		return nil, fmt.Errorf("a package filter cannot say %q for %s here (it would say %q)", want, s.Name, got)
	}
	key := "packages." + strconv.Itoa(mine.Index)
	if !mine.Object { // a bare "npm:x" string becomes an object
		if !keep {
			return nil, nil
		}
		return []settings.Edit{{Layer: layer, Key: key, Value: map[string]any{"source": mine.Source, kind: next}}}, nil
	}
	if !keep {
		return []settings.Edit{{Layer: layer, Key: key + "." + kind, Delete: true}}, nil
	}
	return []settings.Edit{{Layer: layer, Key: key + "." + kind, Value: next}}, nil
}

var _ = gjson.Result{}
