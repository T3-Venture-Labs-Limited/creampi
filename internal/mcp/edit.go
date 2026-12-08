package mcp

import (
	"fmt"
	"slices"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
)

const fileName = "mcp.json"

// field is what a plan changes on a server.
type field string

const (
	fEnabled  field = "enabled"
	fExposure field = "exposure"
)

// PlanEnabled turns a server on or off at one scope.
func PlanEnabled(set *settings.Set, servers []Server, name string, layer settings.Layer, on bool) ([]settings.Edit, error) {
	return plan(set, servers, name, layer, fEnabled, on, "")
}

// PlanExposure sets a server's exposure at one scope.
func PlanExposure(set *settings.Set, servers []Server, name string, layer settings.Layer, exposure string) ([]settings.Edit, error) {
	if !slices.Contains(Exposures, exposure) {
		return nil, fmt.Errorf("exposure must be one of %v", Exposures)
	}
	return plan(set, servers, name, layer, fExposure, false, exposure)
}

// plan writes to the file that defines the server, or adds a project override
// for a user-level server when the scope is Project. It reads its own result
// back and refuses a plan that changes any other server or does not give the
// asked value.
func plan(set *settings.Set, servers []Server, name string, layer settings.Layer, f field, on bool, exposure string) ([]settings.Edit, error) {
	s, ok := Find(servers, name)
	if !ok {
		return nil, fmt.Errorf("no server %q", name)
	}
	if s.Source == "extension" {
		return nil, fmt.Errorf("%s is registered by an extension: add an entry with the same name to mcp.json to change it", name)
	}
	if layer != settings.User && layer != settings.Project {
		return nil, fmt.Errorf("MCP changes are saved at user or project scope")
	}
	if layer == settings.Project && !set.ProjectTrusted() {
		return nil, fmt.Errorf("the project is not trusted: project scope is not available")
	}
	if layer == settings.User && s.Layer == settings.Project {
		return nil, fmt.Errorf("%s is defined by this project's mcp.json: use project scope", name)
	}
	key := fmt.Sprintf("mcpServers.%s.%s", name, f)
	var edit settings.Edit
	definer := layer == s.Layer // the file that defines the server
	switch {
	case f == fEnabled && definer && on:
		edit = settings.Edit{Layer: layer, File: fileName, Key: key, Delete: true} // enabled is the default
	case f == fEnabled:
		edit = settings.Edit{Layer: layer, File: fileName, Key: key, Value: on}
	case f == fExposure && definer && exposure == "codemode":
		edit = settings.Edit{Layer: layer, File: fileName, Key: key, Delete: true} // the default
	default:
		edit = settings.Edit{Layer: layer, File: fileName, Key: key, Value: exposure}
	}
	if !definer && f == fEnabled && on {
		edit = settings.Edit{Layer: layer, File: fileName, Key: key, Value: true} // an override must say it, to beat the user's false
	}
	edits := []settings.Edit{edit}

	sim, err := set.Simulate(edits)
	if err != nil {
		return nil, err
	}
	after, _ := Load(sim, nil)
	// compare with the same extension-less view
	before, _ := Load(set, nil)
	for _, a := range after {
		b, had := Find(before, a.Name)
		if a.Name == name {
			if f == fEnabled && a.Enabled != on {
				return nil, fmt.Errorf("the edit would leave %s %s", name, onOff(a.Enabled))
			}
			if f == fExposure && a.Exposure != exposure {
				return nil, fmt.Errorf("the edit would leave %s with exposure %s", name, a.Exposure)
			}
			continue
		}
		if !had || b.Enabled != a.Enabled || b.Exposure != a.Exposure {
			return nil, fmt.Errorf("that change would also alter %s: refusing", a.Name)
		}
	}
	return edits, nil
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
