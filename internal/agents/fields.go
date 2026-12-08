package agents

import (
	"sort"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
)

// Kind is how a field is edited.
type Kind string

const (
	KindText   Kind = "text"   // one line
	KindBool   Kind = "bool"   // true or false
	KindEnum   Kind = "enum"   // one of a few words
	KindList   Kind = "list"   // comma-separated items
	KindNumber Kind = "number" // a whole number
	KindBlock  Kind = "block"  // nested or long text, shown but edited in the file or editor
)

// Spec describes one agent field the window shows.
type Spec struct {
	Key   string
	Label string
	Kind  Kind
	Enum  []string
	Help  string
	// Default is what pi-subagents does when the field is absent, for the display.
	Default string
}

// Specs are the fields the window shows, in order.
var Specs = []Spec{
	{Key: "description", Label: "Description", Kind: KindText, Help: "What the agent is for. The model reads it when choosing an agent."},
	{Key: "model", Label: "Model", Kind: KindText, Help: "provider/model, or empty to inherit the session's model.", Default: "inherits"},
	{Key: "thinking", Label: "Thinking level", Kind: KindText, Help: "off, minimal, low, medium, high, xhigh, max; empty inherits.", Default: "inherits"},
	{Key: "tools", Label: "Tools", Kind: KindList, Help: "The tools the agent may use (a strict allowlist). Empty means Pi's normal built-in tools.", Default: "Pi's built-in tools"},
	{Key: "excludeTools", Label: "Excluded tools", Kind: KindList, Help: "Tools removed after the allowlist is applied."},
	{Key: "extensions", Label: "Extensions", Kind: KindList, Help: "Extension files the child loads. Empty list: none. Absent: a background child loads the parent's.", Default: "ambient"},
	{Key: "subagentOnlyExtensions", Label: "Child-only extensions", Kind: KindList, Help: "Extensions loaded only in this agent's child sessions."},
	{Key: "skills", Label: "Skills", Kind: KindList, Help: "Skills the child gets, whatever 'inherit skills' says."},
	{Key: "systemPromptMode", Label: "Prompt mode", Kind: KindEnum, Enum: []string{"replace", "append"}, Help: "replace: only this agent's prompt. append: after Pi's normal prompt.", Default: "replace"},
	{Key: "inheritProjectContext", Label: "Inherit project context", Kind: KindBool, Help: "Keep the repository's AGENTS.md / CLAUDE.md instructions."},
	{Key: "inheritGlobalContext", Label: "Inherit global context", Kind: KindBool, Help: "Also keep your global context file. Only matters when project context is inherited.", Default: "false"},
	{Key: "inheritSkills", Label: "Inherit skills", Kind: KindBool, Help: "Let the child see Pi's discovered skills catalog.", Default: "false"},
	{Key: "defaultContext", Label: "Context", Kind: KindEnum, Enum: []string{"fresh", "fork"}, Help: "fresh: a new conversation. fork: starts from a copy of the parent's.", Default: "fresh"},
	{Key: "async", Label: "Runs in the background", Kind: KindBool, Help: "Default for a launch that does not say."},
	{Key: "timeoutMs", Label: "Run timeout (ms)", Kind: KindNumber, Help: "How long a run may take; foreground runs default to 30 minutes."},
	{Key: "toolTimeoutMs", Label: "Tool timeout (ms)", Kind: KindNumber, Help: "A hard limit for one tool call."},
	{Key: "allowNestedSubagents", Label: "Can launch subagents", Kind: KindBool, Help: "Lets the child run its own subagents (depth and policy limits still apply).", Default: "false"},
	{Key: "maxSubagentDepth", Label: "Nesting depth", Kind: KindNumber, Help: "How deep this agent's children may nest."},
	{Key: "allowedAgents", Label: "Agents it may launch", Kind: KindList, Help: "Narrows which agents it may start. Empty list: none."},
	{Key: "acceptanceRole", Label: "Acceptance role", Kind: KindEnum, Enum: []string{"read-only", "writer"}, Help: "How a run is judged finished: a reviewer reads, a writer changes files."},
	{Key: "output", Label: "Output file", Kind: KindText, Help: "Where the agent writes its result by default."},
	{Key: "memory", Label: "Memory", Kind: KindBlock, Help: "A persistent notes file for this role (scope and path). Edited in the agent file."},
	{Key: "disabled", Label: "Disabled", Kind: KindBool, Help: "Hide the agent from discovery and from the model.", Default: "false"},
	{Key: "advertise", Label: "Advertised", Kind: KindBool, Help: "List the agent's name and description in the main agent's prompt.", Default: "false"},
}

// overrideFields are the keys subagents.agentOverrides.<name> accepts, by pi-subagents version,
// as read from pi-subagents' own source. Fields not in the list live only in the agent's file.
var overrideFields073 = []string{
	"description", "model", "defaultProvider", "thinking", "fast", "systemPromptMode", "inheritProjectContext",
	"inheritGlobalContext", "inheritSkills", "defaultContext", "acceptanceRole", "disabled", "systemPrompt",
	"output", "outputMode", "defaultReads", "skills", "tools", "excludeTools", "extensions",
	"subagentOnlyExtensions", "mutationTools", "allowNestedSubagents", "allowedAgents", "toolBudget", "machine",
}

// OverrideFields are the override keys for an installed pi-subagents version. 0.79.0 and later
// add "advertise"; a version that is unknown or newer than the newest known uses that list.
func OverrideFields(version string) []string {
	out := append([]string(nil), overrideFields073...)
	if version == "" || packages.Newer(version, "0.78.99") {
		out = append(out, "advertise")
	}
	sort.Strings(out)
	return out
}

// CanOverride reports whether a field can be changed through an override at this version.
func CanOverride(version, key string) bool {
	for _, k := range OverrideFields(version) {
		if k == key {
			return true
		}
	}
	return false
}

// SpecFor finds a field's spec.
func SpecFor(key string) (Spec, bool) {
	for _, s := range Specs {
		if s.Key == key {
			return s, true
		}
	}
	return Spec{}, false
}

func joinList(l []string) string { return strings.Join(l, ", ") }
