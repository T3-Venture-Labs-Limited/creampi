package chat

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
)

// ToolStatus is where a tool call is in its life.
type ToolStatus int

const (
	ToolPending ToolStatus = iota // the model is still writing the call
	ToolRunning
	ToolOK
	ToolError
)

// ToolRow is one tool call: header (icon, name, main argument, extras,
// duration) and a collapsible result body.
type ToolRow struct {
	CallID string
	Name   string
	Status ToolStatus

	args    map[string]any
	result  string
	details map[string]any
	live    map[string]any   // details of the latest partial result (a running call)
	seen    map[string]int64 // when each subagent child was first seen, unix ms
	took    time.Duration    // 0 = unknown
	started time.Time

	// partial is true while args are only what has streamed so far.
	partial bool

	// before is what a write is replacing, when the app could see it.
	before struct {
		known, existed bool
		text           string
	}

	// changes are the files the call was seen to change, for a tool that does not say so itself.
	changes []EditedFile

	clock   *Clock
	hl      *render.Highlighter
	version int
}

// NewToolRow starts a pending row for a call.
func NewToolRow(callID, name string, c *Clock, hl *render.Highlighter) *ToolRow {
	return &ToolRow{CallID: callID, Name: name, clock: c, hl: hl}
}

func (t *ToolRow) ID() string { return "t:" + t.CallID }

func (t *ToolRow) Version() int {
	if t.Animating() {
		return t.version<<20 | t.clock.frame&0xFFFFF
	}
	return t.version << 20
}

// Animating is true while the call is waiting or running (the spinner).
func (t *ToolRow) Animating() bool {
	if t.Status != ToolPending && t.Status != ToolRunning {
		return false
	}
	if t.Name == "subagent" {
		return t.subView().running()
	}
	return true
}

// Result is the result text so far.
func (t *ToolRow) Result() string { return t.result }

// SetArgs sets the call arguments (a JSON object). They are the final ones.
func (t *ToolRow) SetArgs(raw json.RawMessage) {
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil && m != nil {
		t.args = m
		t.partial = false
		t.version++
	}
}

// SetPartialArgs shows the arguments the model has written so far (its text is cut
// wherever the stream is). Only whole members are taken, and a later SetArgs
// replaces them. Once the call has finished or has final arguments, it does nothing.
func (t *ToolRow) SetPartialArgs(text string) {
	if t.Status >= ToolRunning && !t.partial {
		return
	}
	if m, ok := PartialJSON(text); ok {
		t.args = m
		t.partial = true
		t.version++
	}
}

// Pending reports that the arguments are still being written.
func (t *ToolRow) Pending() bool { return t.partial }

// SetBefore records the file a write is about to replace: whether it existed and
// what it held (empty and not existing for a new file).
func (t *ToolRow) SetBefore(existed bool, text string) {
	t.before.known, t.before.existed, t.before.text = true, existed, text
	t.version++
}

// Start marks the call as running.
func (t *ToolRow) Start() {
	if t.Status == ToolPending {
		t.Status, t.started = ToolRunning, t.clock.Now()
		t.version++
	}
}

// Partial records output so far.
func (t *ToolRow) Partial(text string) {
	if text != t.result {
		t.result = text
		t.version++
	}
}

// PartialDetails records the structured progress a running tool sends with each
// partial result (pi-subagents sends children, states and tokens this way).
func (t *ToolRow) PartialDetails(raw json.RawMessage) {
	var d map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &d) != nil || d == nil {
		return
	}
	t.live = d
	t.version++
}

// End finishes the call. durMs < 0 means unknown.
func (t *ToolRow) End(text string, isErr bool, durMs int64, details json.RawMessage) {
	t.result = text
	t.Status = ToolOK
	if isErr {
		t.Status = ToolError
	}
	switch {
	case durMs >= 0:
		t.took = time.Duration(durMs) * time.Millisecond
	case !t.started.IsZero():
		t.took = t.clock.Now().Sub(t.started)
	}
	var d map[string]any
	if json.Unmarshal(details, &d) == nil {
		t.details = d
	}
	t.version++
}

// indent is the nesting depth: nested calls have ids "<parent>/<n>".
func (t *ToolRow) indent() int { return strings.Count(t.CallID, "/") }

// Railed marks items drawn against the work-trail rail. The list continues the
// rail through the gap between two neighbouring railed items.
type Railed interface{ Railed() bool }

// Railed is true: every tool row is on the rail.
func (t *ToolRow) Railed() bool { return true }

// railGlyph is the character of the rail beside tool rows.
const railGlyph = "│"

func (t *ToolRow) Render(width int, st *theme.Styles, expanded bool) []string {
	pad := strings.Repeat("  ", t.indent())
	rail := st.ToolRail.Render(railGlyph) + " "
	w := max(width-2-len(pad), 10) // the rail and its space come off the width
	r := t.renderer()

	var icon string
	switch t.Status {
	case ToolPending, ToolRunning:
		icon = t.clock.Spinner()
	case ToolOK:
		icon = st.OK.Render("✓")
	default:
		icon = st.Err.Render("×")
	}
	main := r.main(t)
	if i := strings.IndexByte(main, '\n'); i >= 0 {
		main = main[:i] + "…"
	}
	name := toolStyle(t.Name, st).Bold(true).Render(t.Name)
	live := t.Status == ToolPending || t.Status == ToolRunning
	if live {
		name = t.clock.Shimmer(t.Name)
	}
	pre := icon + " " + name
	if r.bare && main != "" {
		pre = icon
	}
	if kind := st.Glyphs.Tool(t.Name); kind != "" {
		pre = st.ToolRail.Render(kind) + " " + pre // before the status mark: with the rail, outside the text
	}
	summary := ""
	if r.summary != nil {
		if sm, bad := r.summary(t); sm != "" {
			if bad {
				summary = " " + st.Err.Render(sm)
			} else {
				summary = " " + countsColoured(sm, r.kind, st)
			}
		}
	}
	if sm := changesSummary(t.changes); sm != "" {
		summary += " " + countsColoured(sm, kindBash, st)
	}
	extras := ""
	if ex := t.extras(r.skip); ex != "" {
		extras = " " + st.Muted.Render(ex)
	}
	right := ""
	switch {
	case t.took > 0 && t.Status >= ToolOK:
		right = Elapsed(t.took)
	case t.Status == ToolRunning && !t.started.IsZero():
		right = Live(t.clock.Now().Sub(t.started))
	}
	// What the header keeps when it is too narrow, in order: the summary, then the
	// main argument shortened (a path from its left, so the file name stays), then
	// the extra key=value arguments are dropped first of all.
	room := w - ansi.StringWidth(pre)
	if right != "" {
		room -= ansi.StringWidth(right) + 2
	}
	fits := func(m string) bool {
		return ansi.StringWidth(" "+m)+ansi.StringWidth(summary)+ansi.StringWidth(extras) <= room
	}
	if main != "" && !fits(main) {
		extras = ""
		if !fits(main) {
			main = shortenMain(main, max(room-1-ansi.StringWidth(summary), 8))
		}
	}
	head := pre
	if main != "" {
		if live && r.bare { // bash has no name to shimmer: its command does
			head += " " + t.clock.Shimmer(main)
		} else if r.bare && t.hl != nil {
			head += " " + shellColoured(main, t.hl, st)
		} else {
			head += " " + st.Base.Render(main)
		}
	}
	head += summary + extras
	if right != "" {
		gap := w - ansi.StringWidth(head) - ansi.StringWidth(right)
		if gap >= 2 {
			head += strings.Repeat(" ", gap) + st.Faint.Render(right)
		} else {
			head = ansi.Truncate(head, max(w-ansi.StringWidth(right)-1, 1), "…") + " " + st.Faint.Render(right)
		}
	} else {
		head = ansi.Truncate(head, w, "…")
	}
	out := []string{head}

	limit := t.clock.Density.limit(r.kind, t.Status == ToolError)
	want, hide := limit, limit < 0
	if expanded {
		want, hide = 0, false
	}
	if !hide {
		bc := t.bodyCtx(st, max(w-2, 1), width)
		bc.want = want
		body := r.body(t, bc)
		hint := ""
		if rest := body.total - len(body.lines); rest > 0 {
			hint = "  " + st.Muted.Render(fmt.Sprintf("… %d more lines · space or click to expand", rest))
		}
		if body.tail && hint != "" {
			out = append(out, hint)
		}
		for _, ln := range body.lines {
			out = append(out, "  "+ln)
		}
		if !body.tail && hint != "" {
			out = append(out, hint)
		}
	}
	if len(t.changes) > 0 { // shown whatever the density: a change nobody announced is the news
		budget := changeRows
		if expanded {
			budget = 0
		}
		c := t.bodyCtx(st, max(w-2, 1), width)
		for _, ln := range t.clock.drawFiles(t.changes, c, budget) {
			out = append(out, "  "+ln)
		}
	}
	for i := range out {
		out[i] = rail + pad + out[i]
	}
	return out
}

func (t *ToolRow) bodyCtx(st *theme.Styles, width, full int) bodyCtx {
	return bodyCtx{width: width, full: full, st: st, hl: t.hl, density: t.clock.Density,
		add: lipgloss.NewStyle().Foreground(st.T.DiffAdd), del: lipgloss.NewStyle().Foreground(st.T.DiffDel)}
}

// extras lists up to three other scalar arguments as key=value.
func (t *ToolRow) extras(skip []string) string {
	keys := make([]string, 0, len(t.args))
	for k, v := range t.args {
		switch v.(type) {
		case string, float64, bool:
			if !contains(skip, k) {
				keys = append(keys, k)
			}
		}
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		if len(parts) == 3 {
			break
		}
		s := fmt.Sprint(t.args[k])
		if len([]rune(s)) > 24 {
			s = string([]rune(s)[:23]) + "…"
		}
		parts = append(parts, k+"="+strings.ReplaceAll(s, "\n", "⏎"))
	}
	return strings.Join(parts, " ")
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// ---- renderers ----

type bodyCtx struct {
	width   int // the width the body may use
	full    int // the whole chat width, for deciding between layouts
	st      *theme.Styles
	hl      *render.Highlighter
	want    int // lines to produce; 0 = all
	density Density
	add     lipgloss.Style
	del     lipgloss.Style
}

type toolBody struct {
	lines []string // the lines to show (at most want when want > 0)
	total int      // the full line count
	tail  bool     // lines are the end of the output: the "more lines" hint goes above them
}

type toolRenderer struct {
	main    func(t *ToolRow) string
	skip    []string                                 // argument keys the main text already shows
	summary func(t *ToolRow) (text string, bad bool) // optional: a short result summary after the main argument; bad draws it in the error colour
	body    func(t *ToolRow, c bodyCtx) toolBody
	kind    bodyKind // which density limit applies to the body
	bare    bool     // the main text says what the tool is (bash's "$"), so the name is left out
}

// aliases are tools from extensions that are drawn like a built-in one.
var aliases = map[string]string{
	"ffgrep": "grep", "fffind": "find", "ast_grep_search": "grep",
	"web_search": "web", "web_fetch": "web", "web_research": "web",
	"todo": "todo", "rpiv-todo": "todo",
}

// rendererFor finds the renderer for a tool: its own name, then a known alias, then
// the shape of its arguments (a pattern with a path is a search), then the generic row.
func (t *ToolRow) renderer() toolRenderer {
	if r, ok := registry[t.Name]; ok {
		return r
	}
	if to, ok := aliases[t.Name]; ok {
		if r, ok := registry[to]; ok {
			return r
		}
	}
	if _, hasPattern := t.args["pattern"].(string); hasPattern {
		_, hasPath := t.args["path"]
		_, hasPaths := t.args["paths"]
		if r, ok := registry["grep"]; ok && (hasPath || hasPaths) {
			return r
		}
	}
	return genericRenderer
}

func (t *ToolRow) str(key string) string {
	if s, ok := t.args[key].(string); ok {
		return s
	}
	return ""
}

func (t *ToolRow) firstStr(keys ...string) string {
	for _, k := range keys {
		if s := t.str(k); s != "" {
			return s
		}
	}
	return ""
}

// plainBody is the result text, wrapped and dimmed; errors in the error colour.
func plainBody(t *ToolRow, c bodyCtx) toolBody {
	txt := strings.TrimRight(t.result, "\n")
	if strings.TrimSpace(txt) == "" {
		return toolBody{}
	}
	style := c.st.Subtle
	if t.Status == ToolError {
		style = c.st.Err
	}
	all := strings.Split(ansi.Wrap(txt, c.width, ""), "\n")
	return capLines(all, c.want, func(s string) string { return style.Render(s) })
}

func capLines(all []string, want int, f func(string) string) toolBody {
	show := all
	if want > 0 && len(all) > want {
		show = all[:want]
	}
	out := make([]string, len(show))
	for i, s := range show {
		out[i] = f(s)
	}
	return toolBody{lines: out, total: len(all)}
}

// codeBody shows source with syntax colour. Only the lines that will be shown
// are highlighted.
func codeBody(code, file string, c bodyCtx) toolBody {
	code = strings.TrimRight(code, "\n")
	if strings.TrimSpace(code) == "" {
		return toolBody{}
	}
	all := strings.Split(code, "\n")
	show := all
	if c.want > 0 && len(all) > c.want {
		show = all[:c.want]
	}
	hl := c.hl.Lines(strings.Join(show, "\n"), file)
	for i := range hl {
		hl[i] = ansi.Truncate(hl[i], c.width, "…")
	}
	return toolBody{lines: hl, total: len(all)}
}

var genericRenderer = toolRenderer{
	main: func(t *ToolRow) string {
		if s := t.firstStr("command", "path", "file_path", "filePath", "pattern", "query", "url", "name", "action", "input"); s != "" {
			return s
		}
		keys := make([]string, 0, len(t.args))
		for k, v := range t.args {
			if _, ok := v.(string); ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			return t.str(keys[0])
		}
		return ""
	},
	body: plainBody,
}

func init() {
	// The generic renderer skips whichever key it showed as the main argument.
	genericRenderer.skip = []string{"command", "path", "file_path", "filePath", "pattern", "query", "url", "name", "action", "input"}
}

// registry maps a tool name to its renderer. Each tool_*.go file registers its own.
var registry = map[string]toolRenderer{}

// CopyText is the call and its result without any decoration.
func (t *ToolRow) CopyText() string {
	r := t.renderer()
	head := t.Name
	if m := r.main(t); m != "" {
		if r.bare {
			head = m
		} else {
			head += " " + m
		}
	}
	return strings.TrimRight(head+"\n"+t.result, "\n")
}

// shortenMain fits a main argument into n cells. A path (no spaces, with a slash)
// loses its beginning, so the file name stays visible; anything else loses its end.
func shortenMain(s string, n int) string {
	if ansi.StringWidth(s) <= n {
		return s
	}
	if n <= 1 {
		return "…"
	}
	if !strings.ContainsAny(s, " \t") && strings.Contains(s, "/") {
		rs := []rune(s)
		for len(rs) > 1 && ansi.StringWidth("…"+string(rs)) > n {
			rs = rs[1:]
		}
		return "…" + string(rs)
	}
	return ansi.Truncate(s, n, "…")
}

// File is the one file or folder the call names: the value of path, file_path or file in its
// arguments, when those hold exactly one distinct value.
func (t *ToolRow) File() (string, bool) {
	seen := map[string]bool{}
	var out string
	for _, k := range []string{"path", "file_path", "file"} {
		if s, ok := t.args[k].(string); ok && strings.TrimSpace(s) != "" {
			if !seen[s] {
				seen[s] = true
				out = s
			}
		}
	}
	if len(seen) != 1 {
		return "", false
	}
	return out, true
}
