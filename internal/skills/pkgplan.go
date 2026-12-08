package skills

import (
	"fmt"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

// Item is one extension or skill file of a package, as the planner sees it.
type Item struct {
	File string // the path the filter entries are matched against
	Base string // the package folder
}

func (i Item) skill(identity string) Skill {
	return Skill{File: i.File, Origin: Origin{Kind: "package", Package: identity, Base: i.Base}}
}

// itemStates reads every peer's on/off state out of a settings snapshot.
func itemStates(set *settings.Set, identity, kind string, peers []Item) map[string]bool {
	out := map[string]bool{}
	for _, ep := range set.EffectivePackages() {
		if ep.Identity != identity {
			continue
		}
		for _, p := range peers {
			out[p.File], _ = PackageItemState(ep, kind, p.File, p.Base)
		}
	}
	return out
}

// checkOthers refuses an edit that moves any peer other than the named ones, or
// leaves a named one different from want.
func checkOthers(set *settings.Set, edits []settings.Edit, identity, kind string, peers []Item, named map[string]bool, wantOn func(Item) (bool, bool)) error {
	sim, err := set.Simulate(edits)
	if err != nil {
		return err
	}
	before, after := itemStates(set, identity, kind, peers), itemStates(sim, identity, kind, peers)
	for _, p := range peers {
		if named[p.File] {
			if w, ok := wantOn(p); ok && after[p.File] != w {
				return fmt.Errorf("the %s filter would leave %s %s instead of %s", kind, p.File, onOff(after[p.File]), onOff(w))
			}
			continue
		}
		if before[p.File] != after[p.File] {
			return fmt.Errorf("that change would also switch %s %s: refusing", p.File, onOff(after[p.File]))
		}
	}
	return nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// PlanPackageItem turns one extension or skill of a package on, off or back to
// inherit at one scope. peers lists all items of that kind in the package, so the
// result can be checked: no other item may change state.
func PlanPackageItem(set *settings.Set, identity, kind string, item Item, peers []Item, layer settings.Layer, want Want) ([]settings.Edit, error) {
	if layer != settings.User && layer != settings.Project {
		return nil, fmt.Errorf("package filters are saved at user or project scope")
	}
	if layer == settings.Project && !set.ProjectTrusted() {
		return nil, fmt.Errorf("the project is not trusted: project scope is not available")
	}
	edits, err := planPackage(set, item.skill(identity), kind, layer, want)
	if err != nil || len(edits) == 0 {
		return edits, err
	}
	named := map[string]bool{item.File: true}
	wantOn := func(Item) (bool, bool) {
		switch want {
		case On:
			return true, true
		case Off:
			return false, true
		}
		return false, false // inherit: whatever the layers below say
	}
	if err := checkOthers(set, edits, identity, kind, peers, named, wantOn); err != nil {
		return nil, err
	}
	return edits, nil
}

// PlanPackageAll turns a whole package's extensions or skills on or off at one
// scope. At user scope that is the filter itself ([] = none, omitted = all). At
// project scope the user's entry must not be replaced, so every item that would
// change gets its own +/- entry in an autoload:false delta; "on" never turns
// back on anything the user's entry named off unless the user asked for it
// here, which this call is.
func PlanPackageAll(set *settings.Set, identity, kind string, peers []Item, layer settings.Layer, on bool) ([]settings.Edit, error) {
	if layer != settings.User && layer != settings.Project {
		return nil, fmt.Errorf("package filters are saved at user or project scope")
	}
	if layer == settings.Project && !set.ProjectTrusted() {
		return nil, fmt.Errorf("the project is not trusted: project scope is not available")
	}
	var ep *settings.EffectivePackage
	for _, e := range set.EffectivePackages() {
		e := e
		if e.Identity == identity {
			ep = &e
		}
	}
	if ep == nil {
		return nil, fmt.Errorf("package %s is not in the settings", identity)
	}
	var edits []settings.Edit
	var mine *settings.Package
	if layer == settings.User {
		mine = ep.User
	} else {
		mine = ep.Project
	}
	switch {
	case layer == settings.User && mine == nil:
		return nil, fmt.Errorf("package %s is only configured for this project: use project scope", identity)
	case mine != nil && (layer == settings.User || mine.Autoload):
		// a filter that stands alone: [] is none, no filter is all
		key := fmt.Sprintf("packages.%d.%s", mine.Index, kind)
		if !mine.Object {
			if on {
				return nil, nil
			}
			edits = []settings.Edit{{Layer: layer, Key: fmt.Sprintf("packages.%d", mine.Index), Value: map[string]any{"source": mine.Source, kind: []string{}}}}
		} else if on {
			if _, has := mine.Filter(kind); !has {
				return nil, nil
			}
			edits = []settings.Edit{{Layer: layer, Key: key, Delete: true}}
		} else {
			edits = []settings.Edit{{Layer: layer, Key: key, Value: []string{}}}
		}
	default: // project scope: a delta over the user's entry
		base := itemStates(set, identity, kind, peers)
		var list []string
		delta := mine != nil
		if mine != nil {
			list, _ = mine.Filter(kind)
		}
		changed := false
		for _, p := range peers {
			if base[p.File] == on {
				// already so; drop an entry of ours that only repeats the user's state
				before := len(list)
				list = dropExact(list, p.skill(identity), p.Base)
				changed = changed || len(list) != before
				continue
			}
			l, _ := packageList(list, true, p.skill(identity), map[bool]Want{true: On, false: Off}[on], true)
			list, changed = l, true
		}
		if !changed {
			return nil, nil
		}
		if len(list) == 0 {
			if mine != nil && delta {
				edits = []settings.Edit{{Layer: layer, Key: fmt.Sprintf("packages.%d.%s", mine.Index, kind), Delete: true}}
			} else {
				return nil, nil
			}
		} else if mine == nil {
			edits = []settings.Edit{{Layer: layer, Key: "packages.-1", Value: map[string]any{"source": ep.User.Source, "autoload": false, kind: list}}}
		} else {
			edits = []settings.Edit{{Layer: layer, Key: fmt.Sprintf("packages.%d.%s", mine.Index, kind), Value: list}}
		}
	}
	if len(edits) == 0 {
		return nil, nil
	}
	named := map[string]bool{}
	for _, p := range peers {
		named[p.File] = true
	}
	if err := checkOthers(set, edits, identity, kind, peers, named, func(Item) (bool, bool) { return on, true }); err != nil {
		return nil, err
	}
	return edits, nil
}
