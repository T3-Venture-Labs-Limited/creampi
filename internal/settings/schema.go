package settings

import "strconv"

// Apply says how a changed key reaches the running Pi (design S3).
type Apply int

const (
	// ApplyReload needs the bridge's reload (ctx.reload()).
	ApplyReload Apply = iota
	// ApplyLive takes effect through an RPC call.
	ApplyLive
	// ApplyRestart needs a Pi restart on the same session.
	ApplyRestart
	// ApplyNext is read when a new session starts: nothing to apply now.
	ApplyNext
)

// KeySpec describes a Pi setting. The table is written by hand from Pi's
// settings reference (docs/settings.md), and a test fails when an installed Pi
// documents a key that is neither in it nor in notShown.
type KeySpec struct {
	Key        string
	Type       string   // bool, enum, int, string, strings, object, array, modelmap
	Enum       []string // the choices of an enum
	Apply      Apply
	AgentOnly  bool // read from the agent directory only
	GlobalOnly bool // global setting only
	Default    any

	// What the Settings window shows.
	Label   string
	Help    string   // one line: what it does
	Section string   // the group it is listed under
	Owner   string   // another part of creampi edits it (models, tools, resources); no generic row
	Fields  []string // the members of an object (thinkingBudgets) or of each entry of a modelmap
	Mixed   bool     // an enum whose "true", "false" and numbers are written as JSON booleans and numbers
	AutoOK  bool     // an int that may also be the word "auto"
	Min     int      // an int's lowest value
	Max     int      // an int's highest value; 0 means no upper limit
	TUIOnly bool     // changes only Pi's own terminal screen: listed, but no effect under creampi
	Secret  bool     // may hold a credential: only "set" is shown
}

// Settings sections of the window. The first three have their own rows elsewhere.
const (
	SecReasoning = "Reasoning and notices"
	SecContext   = "Context and compaction"
	SecTools     = "Tools"
	SecNetwork   = "Network and retries"
	SecShell     = "Shell and sessions"
	SecImages    = "Images"
	SecPlain     = "Plain pi only"
	SecUpdates   = "Updates and privacy"
)

var thinking = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
var modes = []string{"all", "one-at-a-time"}

// notShown are documented keys the window has no row for, each with the reason.
var notShown = map[string]string{
	"enableAnalytics":   "only used by an experimental first-run setup that creampi never runs",
	"selfUpdateCommand": "only read by `pi update` when it updates Pi itself, which creampi never runs (Pi 1.5)",
}

// NotShown says whether a documented key is deliberately without a row, and why.
func NotShown(key string) (string, bool) { r, ok := notShown[key]; return r, ok }

var schema = []KeySpec{
	// Model and thinking: the Models section edits these.
	{Key: "defaultProvider", Type: "string", Apply: ApplyNext, Owner: "models"},
	{Key: "defaultModel", Type: "string", Apply: ApplyNext, Owner: "models"},
	{Key: "defaultThinkingLevel", Type: "enum", Enum: thinking, Apply: ApplyNext, Default: "medium", Owner: "models"},
	// the model cycle is built at start: a reload does not rebuild it (task 1.2)
	{Key: "enabledModels", Type: "strings", Apply: ApplyRestart, Owner: "models"},
	{Key: "modelThinkingLevels", Type: "modelmap", Enum: thinking, Apply: ApplyNext, Label: "Thinking level per model", Section: SecReasoning,
		Help: "A different starting thinking level for particular models, by provider/model."},
	{Key: "thinkingBudgets", Type: "object", Fields: []string{"minimal", "low", "medium", "high"}, Min: 0, Apply: ApplyRestart, Label: "Thinking budgets", Section: SecReasoning,
		Help: "Tokens a model may think with at each level, for models that take a budget."},

	// Reasoning and notices
	{Key: "hideThinkingBlock", Type: "bool", Default: false, Apply: ApplyNext, Label: "Hide reasoning", Section: SecReasoning,
		Help: "Show only a label where the model reasons, not the text."},
	{Key: "notices.cacheMisses", Type: "bool", Default: false, Apply: ApplyRestart, Label: "Notice: cache misses", Section: SecReasoning,
		Help: "Say in the chat when a reply pays again for a large part of the prompt cache."},
	{Key: "notices.cacheWarming", Type: "bool", Default: false, Apply: ApplyRestart, Label: "Notice: cache warming", Section: SecReasoning,
		Help: "Say in the chat what keeping the prompt cache warm costs."},
	{Key: "notices.compactionCosts", Type: "bool", Default: false, Apply: ApplyRestart, Label: "Notice: compaction cost", Section: SecReasoning,
		Help: "Say in the chat what a compaction or a branch summary costs."},
	{Key: "notices.reasoningDrops", Type: "bool", Default: false, Apply: ApplyRestart, Label: "Notice: dropped reasoning", Section: SecReasoning,
		Help: "Say in the chat when a provider leaves earlier reasoning out of a request."},
	{Key: "cacheWarming", Type: "enum", Enum: []string{"off", "streaming", "idle"}, GlobalOnly: true, Default: "streaming", Apply: ApplyRestart, Label: "Cache warming", Section: SecReasoning,
		Help: "Keep the provider's prompt cache warm during a run, or also between runs."},

	// Interaction
	{Key: "steeringMode", Type: "enum", Enum: modes, Apply: ApplyLive, Default: "one-at-a-time", Owner: "session"},
	{Key: "followUpMode", Type: "enum", Enum: modes, Apply: ApplyLive, Default: "one-at-a-time", Owner: "session"},
	{Key: "externalEditor", Type: "string", Apply: ApplyRestart, Label: "External editor", Section: SecShell,
		Help: "The editor alt+e opens the prompt in. Empty uses $VISUAL, then $EDITOR."},
	{Key: "doubleEscapeAction", Type: "enum", Enum: []string{"tree", "fork", "none"}, Default: "tree", Apply: ApplyRestart, TUIOnly: true, Label: "Double Escape", Section: SecPlain,
		Help: "What Esc Esc does on an empty prompt in plain pi."},
	{Key: "treeFilterMode", Type: "enum", Enum: []string{"default", "no-tools", "user-only", "labeled-only", "all"}, Default: "default", Apply: ApplyRestart, TUIOnly: true, Label: "Tree filter", Section: SecPlain,
		Help: "Which entries plain pi's /tree shows first."},
	{Key: "defaultProjectTrust", Type: "enum", Enum: []string{"ask", "always", "never"}, AgentOnly: true, Default: "ask", Apply: ApplyRestart, Label: "Project trust", Section: SecShell,
		Help: "Whether Pi trusts a project's own settings and extensions when it has no saved decision."},

	// Tools
	{Key: "defaultTools", Type: "strings", Apply: ApplyReload, Default: []string{"read", "bash", "edit", "write"}, Owner: "tools"},
	{Key: "codemode.mode", Type: "enum", Enum: []string{"on", "only"}, Default: "on", Apply: ApplyRestart, Label: "Code mode: how tools show", Section: SecTools,
		Help: "on: tools stay listed and can also be called from scripts. only: the model reaches every tool through code mode."},
	{Key: "codemode.inlineBudget", Type: "int", Default: 3000, Min: 0, Apply: ApplyRestart, Label: "Code mode: description budget", Section: SecTools,
		Help: "Tokens the code mode description may spend listing tools. Others are found by searching."},

	// Sessions and context
	{Key: "sessionDir", Type: "string", Apply: ApplyRestart, Label: "Session folder", Section: SecShell,
		Help: "Where sessions are stored. Relative paths start from the working folder."},
	{Key: "sessionShareDestination", Type: "enum", Enum: []string{"auto", "gist", "radius"}, Default: "auto", Apply: ApplyRestart, Label: "Share destination", Section: SecShell,
		Help: "Where /share uploads to: auto, a GitHub gist, or Radius."},

	// Compaction
	{Key: "compaction.enabled", Type: "bool", Apply: ApplyLive, Default: true, Owner: "session"},
	{Key: "compaction.reserveTokens", Type: "int", Default: 16384, Min: 0, Apply: ApplyRestart, Label: "Compaction: reserved tokens", Section: SecContext,
		Help: "Room kept for the model's answer. Compaction starts when the context gets this close to full."},
	{Key: "compaction.keepRecentTokens", Type: "int", Default: 20000, Min: 0, Apply: ApplyRestart, Label: "Compaction: recent tokens kept", Section: SecContext,
		Help: "How much of the latest conversation compaction keeps as it is, without summarising."},
	{Key: "compaction.modelOverrides", Type: "modelmap", Fields: []string{"reserveTokens", "keepRecentTokens"}, Min: 0, Apply: ApplyRestart, Label: "Compaction per model", Section: SecContext,
		Help: "Different compaction numbers for particular models, by provider/model."},
	{Key: "branchSummary.reserveTokens", Type: "int", Default: 16384, Min: 0, Apply: ApplyRestart, Label: "Branch summary: reserved tokens", Section: SecContext,
		Help: "Room kept for the summary when a branch is summarised."},
	{Key: "branchSummary.skipPrompt", Type: "bool", Default: false, Apply: ApplyRestart, Label: "Branch summary: skip the question", Section: SecContext,
		Help: "Do not ask whether to summarise a branch; go without a summary."},

	// Terminal and display: plain pi's own screen
	{Key: "theme", Type: "string", Default: "system", Apply: ApplyNext, TUIOnly: true, Label: "Pi theme", Section: SecPlain,
		Help: "Plain pi's colour theme. creampi has its own, in Appearance."},
	{Key: "quietStartup", Type: "enum", Enum: []string{"false", "true", "header"}, Mixed: true, Default: false, Apply: ApplyNext, TUIOnly: true, Label: "Quiet startup", Section: SecPlain,
		Help: "Hide plain pi's startup header and resource list."},
	{Key: "tuiMode", Type: "enum", Enum: []string{"regular", "fullscreen"}, Default: "fullscreen", Apply: ApplyNext, TUIOnly: true, Label: "Screen mode", Section: SecPlain,
		Help: "Plain pi's screen mode."},
	{Key: "fullscreenExitOutput", Type: "enum", Enum: []string{"transcript", "resume-hint"}, Default: "transcript", Apply: ApplyNext, TUIOnly: true, Label: "Output on exit", Section: SecPlain,
		Help: "What plain pi prints when its fullscreen mode ends."},
	{Key: "fullscreenScrollbar", Type: "enum", Enum: []string{"auto", "always", "hidden"}, Default: "auto", Apply: ApplyNext, TUIOnly: true, Label: "Scrollbar", Section: SecPlain,
		Help: "Plain pi's transcript scrollbar."},
	{Key: "fullscreenCopyOnSelect", Type: "bool", Default: true, Apply: ApplyNext, TUIOnly: true, Label: "Copy on select", Section: SecPlain,
		Help: "Plain pi copies selected text as soon as it is selected."},
	{Key: "fullscreenWheelScrollLines", Type: "int", AutoOK: true, Default: "auto", Min: 1, Max: 100, Apply: ApplyNext, TUIOnly: true, Label: "Wheel lines", Section: SecPlain,
		Help: "Lines per mouse-wheel event in plain pi, 1 to 100, or auto."},
	{Key: "editorPaddingX", Type: "int", Default: 0, Min: 0, Max: 3, Apply: ApplyNext, TUIOnly: true, Label: "Editor padding", Section: SecPlain,
		Help: "Horizontal padding inside plain pi's prompt, 0 to 3 cells."},
	{Key: "outputPad", Type: "enum", Enum: []string{"0", "1"}, Mixed: true, Default: 1, Apply: ApplyNext, TUIOnly: true, Label: "Output padding", Section: SecPlain,
		Help: "Side padding of plain pi's transcript."},
	{Key: "autocompleteMaxVisible", Type: "int", Default: 5, Min: 3, Max: 20, Apply: ApplyNext, TUIOnly: true, Label: "Autocomplete rows", Section: SecPlain,
		Help: "How many suggestions plain pi's autocomplete shows, 3 to 20."},
	{Key: "showHardwareCursor", Type: "bool", Default: false, Apply: ApplyNext, TUIOnly: true, Label: "Hardware cursor", Section: SecPlain,
		Help: "Plain pi uses the terminal's cursor instead of drawing one. creampi's cursor is in Appearance."},
	{Key: "terminal.showImages", Type: "bool", Default: true, Apply: ApplyNext, TUIOnly: true, Label: "Show images", Section: SecPlain,
		Help: "Plain pi shows inline images when the terminal can. creampi's is in Appearance."},
	{Key: "terminal.imageWidthCells", Type: "int", Default: 60, Min: 1, Apply: ApplyNext, TUIOnly: true, Label: "Image width", Section: SecPlain,
		Help: "How wide plain pi draws an inline image, in cells."},
	{Key: "terminal.clearOnShrink", Type: "bool", Default: false, Apply: ApplyNext, TUIOnly: true, Label: "Clear on shrink", Section: SecPlain,
		Help: "Plain pi clears empty rows when its content gets shorter."},
	{Key: "terminal.showTerminalProgress", Type: "bool", Default: false, Apply: ApplyNext, TUIOnly: true, Label: "Terminal progress", Section: SecPlain,
		Help: "Plain pi shows progress in the terminal tab (OSC 9;4)."},
	{Key: "terminal.hyperlinks", Type: "enum", Enum: []string{"auto", "true", "false"}, Mixed: true, Default: "auto", Apply: ApplyNext, TUIOnly: true, Label: "Hyperlinks", Section: SecPlain,
		Help: "Override plain pi's detection of terminal hyperlinks."},
	{Key: "terminal.images", Type: "enum", Enum: []string{"auto", "kitty", "iterm2", "false"}, Mixed: true, Default: "auto", Apply: ApplyNext, TUIOnly: true, Label: "Image protocol", Section: SecPlain,
		Help: "Override plain pi's detection of the inline-image protocol."},
	{Key: "terminal.trueColor", Type: "enum", Enum: []string{"auto", "true", "false"}, Mixed: true, Default: "auto", Apply: ApplyNext, TUIOnly: true, Label: "True colour", Section: SecPlain,
		Help: "Override plain pi's detection of true colour."},
	{Key: "markdown.codeBlockIndent", Type: "string", Default: "  ", Apply: ApplyNext, TUIOnly: true, Label: "Code block indent", Section: SecPlain,
		Help: "What plain pi puts before each line of a code block."},
	{Key: "markdown.mermaid", Type: "enum", Enum: []string{"off", "final", "streaming"}, Default: "streaming", Apply: ApplyNext, TUIOnly: true, Label: "Mermaid", Section: SecPlain,
		Help: "When plain pi draws Mermaid diagrams."},

	// Images the model sees
	{Key: "images.autoResize", Type: "bool", Default: true, Apply: ApplyRestart, Label: "Resize images", Section: SecImages,
		Help: "Shrink images to at most 2000 by 2000 pixels before they go to the model."},
	{Key: "images.blockImages", Type: "bool", Default: false, Apply: ApplyRestart, Label: "Block images", Section: SecImages,
		Help: "Never send images to the model."},

	// Network and retries
	{Key: "transport", Type: "enum", Enum: []string{"auto", "sse", "websocket", "websocket-cached"}, Default: "auto", Apply: ApplyRestart, Label: "Transport", Section: SecNetwork,
		Help: "How Pi talks to providers that offer more than one way."},
	{Key: "httpProxy", Type: "string", AgentOnly: true, Secret: true, Apply: ApplyRestart, Label: "HTTP proxy", Section: SecNetwork,
		Help: "A proxy for Pi's own web requests. Shown only as set or not, since it can hold a password."},
	{Key: "httpIdleTimeoutMs", Type: "int", Default: 300000, Min: 0, Apply: ApplyRestart, Label: "HTTP idle timeout (ms)", Section: SecNetwork,
		Help: "How long a request may go quiet before Pi gives up. 0 turns the limit off."},
	{Key: "websocketConnectTimeoutMs", Type: "int", Default: 15000, Min: 0, Apply: ApplyRestart, Label: "WebSocket connect timeout (ms)", Section: SecNetwork,
		Help: "How long Pi waits to open a WebSocket. 0 turns the limit off."},
	{Key: "retry.enabled", Type: "bool", Default: true, Apply: ApplyLive, Label: "Retry on errors", Section: SecNetwork,
		Help: "Try again when a request fails for a passing reason."},
	{Key: "retry.maxRetries", Type: "int", Default: 3, Min: 0, Apply: ApplyRestart, Label: "Retries", Section: SecNetwork,
		Help: "How many times Pi tries again."},
	{Key: "retry.baseDelayMs", Type: "int", Default: 2000, Min: 0, Apply: ApplyRestart, Label: "First retry delay (ms)", Section: SecNetwork,
		Help: "The wait before the first retry; it doubles each time."},
	{Key: "retry.maxAgentDelayMs", Type: "int", Default: 60000, Min: 0, Apply: ApplyRestart, Label: "Longest retry delay (ms)", Section: SecNetwork,
		Help: "The longest Pi waits between retries."},
	{Key: "retry.provider.timeoutMs", Type: "int", Min: 0, Apply: ApplyRestart, Label: "Provider request timeout (ms)", Section: SecNetwork,
		Help: "How long one provider request may take. Empty follows the HTTP idle timeout."},
	{Key: "retry.provider.maxRetries", Type: "int", Default: 0, Min: 0, Apply: ApplyRestart, Label: "Provider retries", Section: SecNetwork,
		Help: "Retries the provider library makes itself, before Pi's own."},
	{Key: "retry.provider.maxRetryDelayMs", Type: "int", Default: 60000, Min: 0, Apply: ApplyRestart, Label: "Longest provider delay (ms)", Section: SecNetwork,
		Help: "The longest wait a provider may ask for. 0 removes the limit."},

	// Shell
	{Key: "shellPath", Type: "string", Apply: ApplyRestart, Label: "Shell", Section: SecShell,
		Help: "The shell Pi runs commands in. A leading ~ is your home folder."},
	{Key: "shellCommandPrefix", Type: "string", Apply: ApplyRestart, Label: "Command prefix", Section: SecShell,
		Help: "Text put before every command Pi runs."},
	{Key: "npmCommand", Type: "strings", Apply: ApplyRestart, Label: "npm command", Section: SecShell,
		Help: "The command Pi uses for npm, words separated by spaces (for example: pnpm dlx)."},

	// Resources: their own window
	{Key: "enableSkillCommands", Type: "bool", Apply: ApplyReload, Default: true, Owner: "resources"},
	{Key: "skills", Type: "strings", Apply: ApplyReload, Owner: "resources"},
	{Key: "extensions", Type: "strings", Apply: ApplyReload, Owner: "resources"},
	{Key: "prompts", Type: "strings", Apply: ApplyReload, Owner: "resources"},
	{Key: "themes", Type: "strings", Apply: ApplyReload, Owner: "resources"},
	{Key: "packages", Type: "array", Apply: ApplyReload, Owner: "resources"},

	// Updates and privacy
	{Key: "collapseChangelog", Type: "bool", Default: false, Apply: ApplyNext, TUIOnly: true, Label: "Short changelog", Section: SecPlain,
		Help: "Plain pi shows a condensed changelog after an update."},
	{Key: "warnings.anthropicExtraUsage", Type: "bool", Default: true, Apply: ApplyNext, Label: "Warn about extra usage", Section: SecUpdates,
		Help: "Warn when Anthropic subscription sign-in may use paid extra usage."},
}

// Schema returns the edited keys.
func Schema() []KeySpec { return append([]KeySpec(nil), schema...) }

// SpecFor returns a key's spec; an unknown key gets a plain reload spec.
func SpecFor(key string) KeySpec {
	for _, k := range schema {
		if k.Key == key {
			return k
		}
	}
	return KeySpec{Key: key, Apply: ApplyReload}
}

func defaultFor(key string) (any, bool) {
	for _, k := range schema {
		if k.Key == key && k.Default != nil {
			return k.Default, true
		}
	}
	return nil, false
}

// DefaultTools are Pi's startup tools.
var DefaultTools = []string{"read", "bash", "edit", "write"}

// Coerce turns a choice made in a list into the value written to the file. Most enums
// are strings; one that Mixed also takes switches and numbers ("true", "false", "1")
// writes them as JSON booleans and numbers, which is what Pi reads.
func Coerce(sp KeySpec, choice string) any {
	if !sp.Mixed {
		return choice
	}
	switch choice {
	case "true":
		return true
	case "false":
		return false
	}
	if n, err := strconv.Atoi(choice); err == nil {
		return n
	}
	return choice
}

// Sections lists the generic sections of the Settings window in the order they are drawn.
func Sections() []string {
	return []string{SecReasoning, SecContext, SecTools, SecNetwork, SecShell, SecImages, SecUpdates, SecPlain}
}

// In lists the generic rows of a section, in schema order.
func In(section string) []KeySpec {
	var out []KeySpec
	for _, k := range schema {
		if k.Owner == "" && k.Section == section {
			out = append(out, k)
		}
	}
	return out
}
