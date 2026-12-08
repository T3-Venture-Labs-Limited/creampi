package shelltool

import (
	"fmt"
	"sort"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
)

// Agent is how to start one agent CLI.
type Agent struct {
	Command string
	Args    []string
}

// DefaultAgents are the agent CLIs started by /spawn and spawn.agent unless the
// config says otherwise.
func DefaultAgents() map[string]Agent {
	return map[string]Agent{
		"pi":     {Command: "pi"},
		"codex":  {Command: "codex"},
		"claude": {Command: "claude"},
		"cursor": {Command: "cursor-agent"},
	}
}

// ResolveAgent turns an agent name and optional prompt into the program to run.
// The prompt is the program's final argument, its native startup form.
func ResolveAgent(table map[string]Agent, name, prompt string) ([]string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "pi"
	}
	a, ok := table[name]
	if !ok {
		known := make([]string, 0, len(table))
		for k := range table {
			known = append(known, k)
		}
		sort.Strings(known)
		return nil, fmt.Errorf("no agent %q: known agents are %s", name, strings.Join(known, ", "))
	}
	if a.Command == "" {
		return nil, fmt.Errorf("agent %q has no command", name)
	}
	argv := append([]string{a.Command}, a.Args...)
	if strings.TrimSpace(prompt) != "" {
		argv = append(argv, prompt)
	}
	return argv, nil
}

// MergeAgents is the default table with the config's entries added or replaced.
func MergeAgents(over map[string]config.Agent) map[string]Agent {
	t := DefaultAgents()
	for name, a := range over {
		if strings.TrimSpace(a.Command) != "" {
			t[name] = Agent{Command: a.Command, Args: a.Args}
		}
	}
	return t
}
