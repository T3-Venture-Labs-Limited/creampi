package editor

import "strings"

// Kind says what to do with a submitted line.
type Kind int

const (
	None     Kind = iota
	Prompt        // RPC prompt (also extension commands, which run immediately)
	Steer         // RPC steer
	FollowUp      // RPC follow_up
	Bash          // RPC bash
	Local         // a creampi command
)

func (k Kind) String() string {
	return [...]string{"none", "prompt", "steer", "follow_up", "bash", "local"}[k]
}

// Action is the routing decision.
type Action struct {
	Kind    Kind
	Text    string // message text (or the shell command for Bash)
	Exclude bool   // Bash: keep the output out of the model's context (!!)
	Name    string // Local: command name; Args: the rest
	Args    string
}

// CommandKind classifies a slash command name.
type CommandKind int

const (
	Unknown   CommandKind = iota // not a known command: sent as text
	LocalCmd                     // creampi's own command
	Extension                    // extension command (runs immediately)
	Expanded                     // skill or prompt template (expanded into text)
)

// Route decides what a submitted line means (design D6).
//
//   - `!cmd` runs a shell command; `!!cmd` also keeps its output out of context.
//   - creampi commands run locally and are never sent to Pi.
//   - While Pi works, extension commands go out as prompts (they run at once);
//     everything else becomes a steer, or a follow-up with alt.
//   - While idle, everything is a prompt.
func Route(text string, working, alt bool, classify func(name string) CommandKind) Action {
	t := strings.TrimSpace(text)
	if t == "" {
		return Action{}
	}
	if rest, ok := strings.CutPrefix(t, "!!"); ok {
		if c := strings.TrimSpace(rest); c != "" {
			return Action{Kind: Bash, Text: c, Exclude: true}
		}
		return Action{}
	}
	if rest, ok := strings.CutPrefix(t, "!"); ok {
		if c := strings.TrimSpace(rest); c != "" {
			return Action{Kind: Bash, Text: c}
		}
		return Action{}
	}
	if strings.HasPrefix(t, "/") && classify != nil {
		name, args, _ := strings.Cut(t[1:], " ")
		switch classify(name) {
		case LocalCmd:
			return Action{Kind: Local, Name: name, Args: strings.TrimSpace(args), Text: t}
		case Extension:
			return Action{Kind: Prompt, Text: t}
		}
	}
	switch {
	case !working:
		return Action{Kind: Prompt, Text: t}
	case alt:
		return Action{Kind: FollowUp, Text: t}
	default:
		return Action{Kind: Steer, Text: t}
	}
}
