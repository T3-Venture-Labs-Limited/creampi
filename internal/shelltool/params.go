// Package shelltool is creampi's side of the agent's `shell` tool (design X2):
// it checks a call's parameters, starts and supervises sessions in
// internal/shell, answers queries and sends the agent notices.
package shelltool

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Call is a decoded tool call. Only keys creampi supports get a field.
type Call struct {
	Command string `json:"command"`
	Cwd     string `json:"cwd"`
	Name    string `json:"name"`
	Reason  string `json:"reason"`
	Mode    string `json:"mode"`

	Background *bool `json:"background"`
	Timeout    int   `json:"timeout"` // ms; end the session after this long

	SessionID string   `json:"sessionId"`
	Kill      bool     `json:"kill"`
	Input     string   `json:"input"`
	Submit    bool     `json:"submit"`
	InputKeys []string `json:"inputKeys"`
	InputHex  []string `json:"inputHex"`
	Paste     string   `json:"inputPaste"`

	OutputLines    int  `json:"outputLines"`
	OutputMaxChars int  `json:"outputMaxChars"`
	OutputOffset   *int `json:"outputOffset"`
	Drain          bool `json:"drain"`
	Incremental    bool `json:"incremental"`

	Settings *struct {
		UpdateInterval int `json:"updateInterval"`
		QuietThreshold int `json:"quietThreshold"`
	} `json:"settings"`

	ListBackground    bool            `json:"listBackground"`
	DismissBackground json.RawMessage `json:"dismissBackground"` // true, or a session id
	Attach            string          `json:"attach"`

	HandsFree *HandsFree `json:"handsFree"`
	Monitor   *Monitor   `json:"monitor"`
	Spawn     *Spawn     `json:"spawn"`

	MonitorStatus       bool   `json:"monitorStatus"`
	MonitorEvents       bool   `json:"monitorEvents"`
	MonitorSessionID    string `json:"monitorSessionId"`
	MonitorEventLimit   int    `json:"monitorEventLimit"`
	MonitorEventOffset  int    `json:"monitorEventOffset"`
	MonitorSinceEventID int    `json:"monitorSinceEventId"`
	MonitorTriggerID    string `json:"monitorTriggerId"`
}

// HandsFree configures dispatch and hands-free sessions.
type HandsFree struct {
	UpdateMode      string `json:"updateMode"` // on-quiet (default) or interval
	UpdateInterval  int    `json:"updateInterval"`
	QuietThreshold  int    `json:"quietThreshold"`
	GracePeriod     int    `json:"gracePeriod"`
	UpdateMaxChars  int    `json:"updateMaxChars"`
	MaxTotalChars   int    `json:"maxTotalChars"`
	AutoExitOnQuiet *bool  `json:"autoExitOnQuiet"`
}

// Spawn starts a configured agent CLI.
type Spawn struct {
	Agent  string `json:"agent"`
	Prompt string `json:"prompt"`
}

// Monitor is a stream monitor.
type Monitor struct {
	Strategy string    `json:"strategy"`
	Triggers []Trigger `json:"triggers"`
	Persist  *struct {
		StopAfterFirstEvent bool `json:"stopAfterFirstEvent"`
		MaxEvents           int  `json:"maxEvents"`
	} `json:"persistence"`
	Throttle *struct {
		DedupeExactLine *bool `json:"dedupeExactLine"`
		CooldownMs      int   `json:"cooldownMs"`
	} `json:"throttle"`
}

// Trigger matches output lines by literal text or by regular expression.
type Trigger struct {
	ID         string `json:"id"`
	Literal    string `json:"literal"`
	Regex      string `json:"regex"`
	CooldownMs int    `json:"cooldownMs"`
}

// Rejected names an option creampi does not support. The call starts nothing.
type Rejected struct {
	Option string
	Why    string
}

func (r *Rejected) Error() string {
	return fmt.Sprintf("the option %q is not supported by creampi's shell tool: %s. Nothing was started", r.Option, r.Why)
}

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

var (
	accepted = set("command", "cwd", "name", "reason", "mode", "background", "sessionId", "kill", "input", "submit",
		"inputKeys", "inputHex", "inputPaste", "outputLines", "outputMaxChars", "outputOffset", "drain", "incremental",
		"settings", "timeout", "listBackground", "dismissBackground", "attach", "handsFree", "monitor", "spawn",
		"monitorStatus", "monitorEvents", "monitorSessionId", "monitorEventLimit", "monitorEventOffset",
		"monitorSinceEventId", "monitorTriggerId")
	// reporting-only options of the old tool: accepted and ignored
	ignored = set("handoffPreview", "handoffSnapshot")

	acceptedHandsFree = set("updateMode", "updateInterval", "quietThreshold", "gracePeriod", "updateMaxChars", "maxTotalChars", "autoExitOnQuiet")
	acceptedSettings  = set("updateInterval", "quietThreshold")
	acceptedSpawn     = set("agent", "prompt")
	acceptedMonitor   = set("strategy", "triggers", "persistence", "throttle")
	acceptedTrigger   = set("id", "literal", "regex", "cooldownMs")
	acceptedPersist   = set("stopAfterFirstEvent", "maxEvents")
	acceptedThrottle  = set("dedupeExactLine", "cooldownMs")
	validModes        = set("interactive", "hands-free", "dispatch", "monitor")
)

// reasons why known options of the old tool are not available
var rejectedWhy = map[string]string{
	"outputSelection":   "recoverable output capture is not available",
	"outputView":        "output sources are not available",
	"sourceId":          "output sources are not available",
	"sourceOffset":      "output sources are not available",
	"sourceLimit":       "output sources are not available",
	"spawn.mode":        "forked spawns are not available",
	"spawn.worktree":    "spawning in a worktree is not available",
	"monitor.fileWatch": "only stream monitors are available",
	"monitor.poll":      "only stream monitors are available",
	"monitor.detector":  "only stream monitors are available",
	"monitor.semantic":  "semantic monitoring is not available",
}

func rejectWhy(path string) string {
	if w, ok := rejectedWhy[path]; ok {
		return w
	}
	if strings.HasPrefix(path, "semantic") {
		return "semantic monitoring is not available"
	}
	return "this option does not exist"
}

func keysOf(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil, false
	}
	return m, true
}

// checkKeys rejects the first key of obj that is not in allowed (sorted, so the
// answer does not depend on map order).
func checkKeys(prefix string, obj map[string]json.RawMessage, allowed map[string]bool) *Rejected {
	names := make([]string, 0, len(obj))
	for k := range obj {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if !allowed[k] {
			path := k
			if prefix != "" {
				path = prefix + "." + k
			}
			return &Rejected{Option: path, Why: rejectWhy(path)}
		}
	}
	return nil
}

// Parse decodes a call and rejects, by name, every option creampi does not
// support. A rejected call must start nothing, so this runs before anything else.
func Parse(raw json.RawMessage) (Call, error) {
	var c Call
	top, ok := keysOf(raw)
	if !ok {
		return c, fmt.Errorf("the tool arguments must be a JSON object")
	}
	names := make([]string, 0, len(top))
	for k := range top {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		if !accepted[k] && !ignored[k] {
			return c, &Rejected{Option: k, Why: rejectWhy(k)}
		}
	}
	// nested objects
	if v, has := top["handsFree"]; has {
		if o, ok := keysOf(v); ok {
			if r := checkKeys("handsFree", o, acceptedHandsFree); r != nil {
				return c, r
			}
		}
	}
	if v, has := top["settings"]; has {
		if o, ok := keysOf(v); ok {
			if r := checkKeys("settings", o, acceptedSettings); r != nil {
				return c, r
			}
		}
	}
	if v, has := top["spawn"]; has {
		if o, ok := keysOf(v); ok {
			if m, set := o["mode"]; set && strings.Trim(string(m), `" `) != "fresh" {
				return c, &Rejected{Option: "spawn.mode", Why: rejectWhy("spawn.mode")}
			}
			if w, set := o["worktree"]; set && strings.TrimSpace(string(w)) == "true" {
				return c, &Rejected{Option: "spawn.worktree", Why: rejectWhy("spawn.worktree")}
			}
			delete(o, "mode")
			delete(o, "worktree")
			if r := checkKeys("spawn", o, acceptedSpawn); r != nil {
				return c, r
			}
		}
	}
	if v, has := top["monitor"]; has {
		if o, ok := keysOf(v); ok {
			if s, set := o["strategy"]; set && strings.Trim(string(s), `" `) != "stream" {
				return c, &Rejected{Option: "monitor.strategy", Why: fmt.Sprintf("the strategy %s is not available, only \"stream\"", strings.TrimSpace(string(s)))}
			}
			if r := checkKeys("monitor", o, acceptedMonitor); r != nil {
				return c, r
			}
			if t, set := o["triggers"]; set {
				var items []json.RawMessage
				_ = json.Unmarshal(t, &items)
				for i, it := range items {
					if to, ok := keysOf(it); ok {
						if r := checkKeys(fmt.Sprintf("monitor.triggers[%d]", i), to, acceptedTrigger); r != nil {
							if strings.HasSuffix(r.Option, ".threshold") {
								r.Why = "threshold triggers are not available"
							}
							return c, r
						}
					}
				}
			}
			if p, set := o["persistence"]; set {
				if po, ok := keysOf(p); ok {
					if r := checkKeys("monitor.persistence", po, acceptedPersist); r != nil {
						return c, r
					}
				}
			}
			if p, set := o["throttle"]; set {
				if po, ok := keysOf(p); ok {
					if r := checkKeys("monitor.throttle", po, acceptedThrottle); r != nil {
						return c, r
					}
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return c, fmt.Errorf("bad arguments: %w", err)
	}
	if c.Mode != "" && !validModes[c.Mode] {
		return c, fmt.Errorf("mode must be interactive, hands-free, dispatch or monitor, not %q", c.Mode)
	}
	return c, nil
}
