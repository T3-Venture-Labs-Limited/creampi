package app

import "github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"

// cmdDef is one creampi command in the commands dialog's Commands tab: its label, what
// it does, the key that runs it (an ID in the key table) and how it is run. A command
// that is also typed as /name lists every such name in slashes, the first one being the
// one shown first and the one a "local" action runs.
type cmdDef struct {
	label   string
	desc    string
	action  string   // what the palette does on enter, or "local" for a /name command
	slashes []string // the /names that run it, without the slash (nil when there is none)
	keyID   string   // the key table entry that runs it, "" when it has no key
}

// sl lists the slash names of a command.
func sl(names ...string) []string { return names }

// commandTable is every creampi command, in the order the dialog lists them.
func commandTable() []cmdDef {
	return []cmdDef{
		{"New session", "start a fresh session", "new", sl("new"), ""},
		{"Resume", "open the session browser", "resume", sl("resume", "sessions"), "sessions"},
		{"Fork", "copy an earlier prompt into a new session", "fork", sl("fork"), ""},
		{"Clone", "copy this branch into a new session", "clone", sl("clone"), ""},
		{"Tree", "jump to an earlier reply", "tree", sl("tree"), ""},
		{"OpenSpec changes", "browse and act on OpenSpec changes", "openspec", nil, ""},
		{"Settings", "appearance, session options and models", "settings", sl("settings"), "settings"},
		{"Worktrees", "switch to a git worktree", "worktrees", nil, ""},
		{"pi-lens reports", "diagnostics and lens reports", "lens", nil, ""},
		{"Usage", "how much of each subscription's limits is used, and when it resets", "usage", sl("usage"), ""},
		{"Diff viewer", "review what this branch and the agent's last turn changed", "diff", sl("diff"), ""},
		{"Subagent fleet", "see and steer subagent runs", "fleet", nil, "fleet"},
		{"Subagent agents", "how each subagent is set up, and change it", "local", sl("agents"), ""},
		{"Ask a side question", "ask without touching this conversation", "btw", sl("btw"), "btw"},
		{"Spawn an agent", "start pi, codex, claude or cursor in a shell session", "spawn", sl("spawn"), "shell.spawn"},
		{"Attach to a shell session", "open a shell session in the session view", "attach", sl("attach"), "shell.attach"},
		{"Take over a shell session", "give a shell session the whole terminal", "takeover", sl("takeover"), ""},
		{"Dismiss a shell session", "end and remove a shell session", "dismiss", sl("dismiss"), ""},
		{"Compact session", "summarise the conversation to free context: /compact <text> starts at once", "compact", sl("compact"), ""},
		{"Rename", "name this session: /name <text> sets it at once", "rename", sl("name"), ""},
		{"Export", "write the session to a file", "export", sl("export"), ""},
		{"Health", "what is broken or wasteful in this profile, and how to fix it", "health", sl("health"), ""},
		{"Notifications", "what Pi, extensions and creampi announced: updates, skills defined twice, warnings; copy one or all", "notifications", sl("notifications"), ""},
		{"Problems", "every error and warning pi-lens reported, and extensions that failed to load", "problems", sl("problems"), ""},
		{"Outline", "the prompts and answers of this conversation, to go to one", "outline", sl("outline"), "chat.outline"},
		{"Prompt history", "find something you typed before, in this session or another one in this folder, and put it back in the prompt", "history", sl("history"), "prompt.history"},
		{"Annotate trace", "score, comment on or queue the Langfuse trace of the last turn (ga does it for the turn under the cursor)", "annotate", sl("annotate"), ""},
		{"Context", "what fills the model's context, and what each skill and tool adds to every request", "context", sl("context"), ""},
		{"Session info", "model, tokens and files of this session", "info", sl("session"), ""},
		{"Model", "choose the model", "model", sl("model"), "models"},
		{"Thinking", "choose the reasoning level", "think", sl("thinking"), "thinking"},
		{"Themes", "choose a colour theme", "theme", nil, ""},
		{"Toggle sidebar / header", "switch between the sidebar and the header", "toggle", nil, "layout"},
		{"Keyboard shortcuts", "every key, grouped and searchable", "local", sl("hotkeys"), "help"},
		{"Copy last reply", "copy the last answer", "copy", sl("copy"), ""},
		{"Reload Pi", "apply saved changes to Pi", "local", sl("reload"), ""},
		{"Model patterns", "which models ctrl+p cycles", "local", sl("scoped-models"), ""},
		{"Skills window", "turn skills on and off", "local", sl("skills"), ""},
		{"Extensions", "packages and extensions", "local", sl("extensions"), ""},
		{"Update extensions", "install every extension update that is available: /reload then loads them (/update pi updates Pi itself)", "local", sl("update"), ""},
		{"Update Pi", "update Pi itself, after a confirmation: Pi is stopped, updated and started again on this session", "updatepi", nil, ""},
		{"MCP servers", "MCP servers and their tools", "local", sl("mcp"), ""},
		{"Tools", "which tools the model gets", "local", sl("tools"), ""},
		{"Memory", "memory files and what is injected", "local", sl("memory"), ""},
		{"Secrets", "this profile's secret variables for the agent: add one, open the file", "local", sl("secrets"), ""},
		{"Secrets: open file", "edit this profile's secrets file in your editor (a pane to the right in tmux)", "local", sl("secrets-file"), ""},
		{"Sign in", "sign in to a provider: /login <provider> goes straight to it", "local", sl("login"), ""},
		{"Sign out", "remove a provider's stored sign-in", "local", sl("logout"), ""},
		{"Share session", "needs plain pi", "local", sl("share"), ""},
		{"Report a bug", "needs plain pi", "local", sl("bug"), ""},
		{"Import session", "open a session file: /import <path>", "local", sl("import"), ""},
		{"Changelog", "what changed in this Pi", "local", sl("changelog"), ""},
		{"Quit", "leave creampi", "quit", sl("quit"), ""},
	}
}

// keyFor is the key shown for a key table entry ("" when there is none).
func keyFor(id string) string {
	if id == "" {
		return ""
	}
	for _, a := range keys.Table() {
		if a.ID == id {
			return a.Key
		}
	}
	return ""
}
