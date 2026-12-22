package chat

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The pi-subagents `subagent` tool row (design W2). While a call runs, Pi sends
// a partial result with structured details on every change: single and chain
// calls carry results[].progress, workflows carry workflowChildren and
// workflow.trace. The row turns those into one line per child.

// SubChild is one child run as the row shows it. Every field except State is
// optional: pi-subagents omits what it does not know, and a missing field draws
// no line.
type SubChild struct {
	Key        string
	Agent      string
	Model      string
	State      string // queued, running, attention, done, failed, stopped
	Tool       string // the tool it is using now
	ToolArgs   string // what that tool is working on
	ToolSince  int64  // when the current tool started, unix milliseconds
	Task       string
	Output     string // its latest output line
	Turns      int
	Tools      int
	Tokens     int
	Cost       float64
	RunID      string
	Started    int64 // unix milliseconds; 0 when unknown
	DurationMs int64 // set once finished; -1 while running
	Activity   string
}

// running reports whether any child is still going, so the row keeps
// redrawing for the elapsed time only while it should.
func (v SubView) running() bool {
	if len(v.Children) == 0 {
		return true
	}
	for _, c := range v.Children {
		switch c.State {
		case "queued", "running", "attention", "":
			return true
		}
	}
	return false
}

// SubView is what a subagent call looks like right now.
type SubView struct {
	Mode       string // single, chain, parallel, workflow
	RunID      string
	Background bool
	Children   []SubChild
	Cost       float64
}

var asyncRe = regexp.MustCompile(`Async (?:run|workflow|chain|parallel)[^\[]*\[([0-9a-fA-F-]{8,})\]`)

// normState maps pi-subagents' state words onto the six the row uses.
func normState(s string) string {
	switch strings.ToLower(s) {
	case "queued", "pending", "waiting":
		return "queued"
	case "running", "started", "in_progress", "active":
		return "running"
	case "needs_attention", "needs-attention", "attention", "blocked":
		return "attention"
	case "completed", "complete", "done", "ok", "success", "succeeded":
		return "done"
	case "failed", "error", "errored", "timeout", "timed_out":
		return "failed"
	case "stopped", "cancelled", "canceled", "interrupted", "aborted":
		return "stopped"
	}
	return "running"
}

func m(o any) map[string]any {
	if x, ok := o.(map[string]any); ok {
		return x
	}
	return nil
}

func str(o map[string]any, k string) string {
	if s, ok := o[k].(string); ok {
		return s
	}
	return ""
}

func num(o map[string]any, k string) int {
	if f, ok := o[k].(float64); ok {
		return int(f)
	}
	return 0
}

func floatof(v any) float64 {
	f, _ := v.(float64)
	return f
}

func int64of(v any) int64 {
	f, ok := v.(float64)
	if !ok || f < 0 {
		return 0
	}
	return int64(f)
}

// oneLine collapses whitespace so a task or tool argument fits one row.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// latestOutput is the newest non-empty line of recentOutput, which may be a
// list of strings or of {text|content} objects, or absent.
func latestOutput(v any) string {
	list, _ := v.([]any)
	for i := len(list) - 1; i >= 0; i-- {
		switch x := list[i].(type) {
		case string:
			if s := oneLine(x); s != "" {
				return s
			}
		case map[string]any:
			for _, k := range []string{"text", "content", "output"} {
				if s := oneLine(str(x, k)); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// childFromProgress reads a results[] entry or a workflow child.
func childFromResult(r map[string]any) SubChild {
	c := SubChild{Agent: str(r, "agent"), Model: str(r, "model"), RunID: str(r, "runId")}
	if k := str(r, "childId"); k != "" {
		c.Key = k
	}
	if pr := m(r["progress"]); pr != nil {
		c.State = normState(str(pr, "status"))
		c.Turns, c.Tokens = num(pr, "turnCount"), num(pr, "tokens")
		if c.Agent == "" {
			c.Agent = str(pr, "agent")
		}
		if c.Model == "" {
			c.Model = str(pr, "model")
		}
		c.Tool = currentTool(pr)
		c.Task = oneLine(str(pr, "task"))
		c.Output = latestOutput(pr["recentOutput"])
		c.ToolArgs = oneLine(str(pr, "currentToolArgs"))
		c.ToolSince = int64of(pr["currentToolStartedAt"])
		c.Tools = num(pr, "toolCount")
		c.Started = int64of(pr["startedAt"])
		c.Activity = str(pr, "activityState")
		if c.Cost == 0 {
			c.Cost = floatof(pr["cost"])
		}
	}
	if c.State == "" {
		if st := str(r, "state"); st != "" {
			c.State = normState(st)
		} else if _, ok := r["exitCode"]; ok {
			if num(r, "exitCode") == 0 {
				c.State = "done"
			} else {
				c.State = "failed"
			}
		} else {
			c.State = "running"
		}
	}
	if c.Task == "" {
		c.Task = oneLine(str(r, "task"))
	}
	if c.Cost == 0 {
		c.Cost = floatof(r["cost"])
	}
	if d := int64of(r["durationMs"]); d > 0 {
		c.DurationMs = d
	}
	if c.Turns == 0 {
		if u := m(r["usage"]); u != nil {
			c.Turns = num(u, "turns")
			if c.Tokens == 0 {
				c.Tokens = num(u, "input") + num(u, "output")
			}
		}
	}
	return c
}

// currentTool is the newest entry of recentTools, which is a list of names or
// of {tool|name, ...} objects.
func currentTool(pr map[string]any) string {
	list, _ := pr["recentTools"].([]any)
	if len(list) == 0 {
		return ""
	}
	switch v := list[len(list)-1].(type) {
	case string:
		return v
	case map[string]any:
		for _, k := range []string{"tool", "name", "toolName"} {
			if s := str(v, k); s != "" {
				return s
			}
		}
	}
	return ""
}

// ParseSub builds the view from the latest details, the call arguments and the
// result text. details may be nil early in a run.
func ParseSub(details, args map[string]any, result string) SubView {
	v := SubView{Mode: str(details, "mode"), RunID: str(details, "runId")}
	if mm := asyncRe.FindStringSubmatch(result); mm != nil {
		v.Background, v.RunID = true, mm[1]
	}
	if cost, ok := details["totalCost"].(float64); ok {
		v.Cost = cost
	}
	if wc := m(details["workflowChildren"]); wc != nil {
		if v.Mode == "" {
			v.Mode = "workflow"
		}
		agents := map[string]string{} // key -> agent, from the trace
		if wf := m(details["workflow"]); wf != nil {
			tr, _ := wf["trace"].([]any)
			for _, t := range tr {
				if tm := m(t); tm != nil && str(tm, "agent") != "" {
					agents[str(tm, "key")] = str(tm, "agent")
				}
			}
		}
		kids, _ := wc["children"].([]any)
		for _, k := range kids {
			if km := m(k); km != nil {
				c := childFromResult(km)
				if c.Agent == "" {
					c.Agent = agents[c.Key]
				}
				v.Children = append(v.Children, c)
			}
		}
		// children the trace has seen but the inventory has not yet
		if len(v.Children) == 0 {
			var keys []string
			for k := range agents {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				v.Children = append(v.Children, SubChild{Key: k, Agent: agents[k], State: "running"})
			}
		}
		return v
	}
	if rs, _ := details["results"].([]any); len(rs) > 0 {
		for i, r := range rs {
			if rm := m(r); rm != nil {
				c := childFromResult(rm)
				if c.Key == "" && len(rs) > 1 {
					c.Key = fmt.Sprint(i + 1)
				}
				v.Children = append(v.Children, c)
			}
		}
		if v.Mode == "" {
			v.Mode = "single"
			if len(rs) > 1 {
				v.Mode = "parallel"
			}
		}
	}
	if len(v.Children) == 0 {
		if a := args["agent"]; a != nil {
			v.Children = []SubChild{{Agent: fmt.Sprint(a), State: "running"}}
		}
	}
	return v
}

var stateIcon = map[string]string{"queued": "·", "running": "◐", "attention": "!", "done": "✓", "failed": "×", "stopped": "■"}

func subTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

// childLine is one child as a line of text without styling.
func childLine(c SubChild) string {
	name := c.Agent
	if c.Key != "" && c.Key != c.Agent {
		if name == "" {
			name = c.Key
		} else {
			name = c.Key + " " + name
		}
	}
	if name == "" {
		name = "child"
	}
	parts := []string{stateIcon[c.State] + " " + name}
	if c.Model != "" {
		parts = append(parts, c.Model)
	}
	switch c.State {
	case "attention":
		parts = append(parts, "needs attention")
	case "queued":
		parts = append(parts, "queued")
	case "failed":
		parts = append(parts, "failed")
	case "stopped":
		parts = append(parts, "stopped")
	}
	if c.Tool != "" && (c.State == "running" || c.State == "attention") {
		parts = append(parts, c.Tool)
	}
	if c.Turns > 0 {
		parts = append(parts, plural(c.Turns, "turn"))
	}
	if c.Tokens > 0 {
		parts = append(parts, subTokens(c.Tokens)+" tok")
	}
	return strings.Join(parts, " · ")
}

// childCard is one child as the row and the pinned block show it. compact is the
// one-line form used when many children run. now drives the elapsed time, which
// is computed at draw time so it keeps counting between updates.
func ChildCard(c SubChild, width int, now time.Time, compact bool) []string {
	head := stateIcon[c.State] + " " + childName(c)
	var bits []string
	if c.Model != "" && !compact {
		bits = append(bits, c.Model)
	}
	if c.State == "done" || c.State == "failed" || c.State == "stopped" {
		if c.Tokens > 0 {
			bits = append(bits, subTokens(c.Tokens)+" tok")
		}
		if c.Cost > 0 {
			bits = append(bits, fmt.Sprintf("$%.2f", c.Cost))
		}
		if c.DurationMs > 0 {
			bits = append(bits, shortDur(time.Duration(c.DurationMs)*time.Millisecond))
		}
	} else {
		if !startedAt(c.Started).IsZero() {
			bits = append(bits, piAge(startedAt(c.Started), now))
		}
		if c.Tokens > 0 {
			bits = append(bits, subTokens(c.Tokens)+" tok")
		}
		if c.Tools > 0 {
			bits = append(bits, plural(c.Tools, "tool"))
		}
	}
	if len(bits) > 0 {
		head += " · " + strings.Join(bits, " · ")
	}
	lines := []string{cut(head, width)}
	key := cardKey{c.Key, c.Agent, c.State, c.Task, c.Tool, c.ToolArgs, c.Output, c.Model, c.Tokens, c.Tools, width, c.Cost, c.ToolSince, c.DurationMs, compact, shownSecond(c, now)}
	if len(cardCache) > 4096 {
		cardCache = map[cardKey][]string{}
	}
	if cached, ok := cardCache[key]; ok {
		cardHits++
		return cached
	}
	if compact {
		cardCache[key] = lines
		return lines
	}
	add := func(label, text string) {
		if text == "" {
			return
		}
		lines = append(lines, cut("    "+label+"  "+text, width))
	}
	switch c.State {
	case "done", "failed", "stopped":
		add("output", c.Output)
	default:
		add("task", c.Task)
		if c.Tool != "" {
			tool := c.Tool
			if c.ToolArgs != "" {
				tool += " " + c.ToolArgs
			}
			if c.ToolSince > 0 {
				tool += " (" + piAge(startedAt(c.ToolSince), now) + ")"
			}
			add("now", tool)
		}
		add("said", c.Output)
	}
	cardCache[key] = append([]string(nil), lines...)
	return lines
}

// cardCache keeps rendered cards so identical partial results do not redraw.
// It is bounded: past the cap it is dropped and rebuilt.
var cardCache = map[cardKey][]string{}

var cardHits int

type cardKey struct {
	key, agent, state, task, tool, args, output, model string
	tokens, tools, width                               int
	cost                                               float64
	toolSince, duration                                int64
	compact                                            bool
	second                                             int64
}

func shownSecond(c SubChild, now time.Time) int64 {
	if now.IsZero() {
		return 0
	}
	at := c.Started
	if c.State == "done" || c.State == "failed" || c.State == "stopped" {
		at = c.DurationMs
	}
	return now.Unix() ^ at
}

func childName(c SubChild) string {
	name := c.Agent
	if c.Key != "" && c.Key != c.Agent {
		if name == "" {
			name = c.Key
		} else {
			name = c.Key + " " + name
		}
	}
	if name == "" {
		name = "child"
	}
	return name
}

func startedAt(ms int64) time.Time {
	if ms <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func shortDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds())
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm%02ds", s/60, s%60)
}

func piAge(from, now time.Time) string {
	if from.IsZero() || now.Before(from) {
		return "0s"
	}
	return shortDur(now.Sub(from))
}

func cut(s string, width int) string {
	if width <= 1 {
		return s
	}
	return ansi.Truncate(s, width, "…")
}

// waitingLine is the row's header while any child is still going.
func waitingLine(v SubView, now time.Time) string {
	n := 0
	var earliest int64
	for _, c := range v.Children {
		switch c.State {
		case "queued", "running", "attention":
			n++
			if c.Started > 0 && (earliest == 0 || c.Started < earliest) {
				earliest = c.Started
			}
		}
	}
	if n == 0 {
		return ""
	}
	word := "subagents"
	if n == 1 {
		word = "subagent"
	}
	line := fmt.Sprintf("waiting for %d %s", n, word)
	if earliest > 0 {
		line += " · " + piAge(startedAt(earliest), now)
	}
	return line
}

// summary counts children by state for a finished call.
func (v SubView) summary() string {
	counts := map[string]int{}
	tok := 0
	for _, c := range v.Children {
		counts[c.State]++
		tok += c.Tokens
	}
	var parts []string
	if len(v.Children) > 1 {
		parts = append(parts, childCount(len(v.Children)))
	}
	for _, st := range []string{"done", "failed", "stopped", "attention", "running", "queued"} {
		if n := counts[st]; n > 0 {
			label := map[string]string{"done": "done", "failed": "failed", "stopped": "stopped", "attention": "need attention", "running": "running", "queued": "queued"}[st]
			parts = append(parts, fmt.Sprintf("%d %s", n, label))
		}
	}
	if tok > 0 {
		parts = append(parts, subTokens(tok)+" tokens")
	}
	if v.Cost > 0 {
		parts = append(parts, fmt.Sprintf("$%.2f", v.Cost))
	}
	return strings.Join(parts, " · ")
}

func (t *ToolRow) subView() SubView {
	d := t.details
	if t.Status < ToolOK && t.live != nil {
		d = t.live
	}
	v := ParseSub(d, t.args, t.result)
	if t.Status < ToolOK {
		t.rememberStarts(&v)
	}
	if t.Status == ToolError { // the call failed: nothing it started is still being waited for
		for i := range v.Children {
			switch v.Children[i].State {
			case "queued", "running", "attention":
				v.Children[i].State = "failed"
			}
		}
	}
	return v
}

// rememberStarts fills a running child's start time from the first moment
// creampi saw it, when pi-subagents sent none, so elapsed time is never blank,
// negative or huge.
func (t *ToolRow) rememberStarts(v *SubView) {
	if t.seen == nil {
		t.seen = map[string]int64{}
	}
	now := t.clock.Now().UnixMilli()
	for i := range v.Children {
		c := &v.Children[i]
		if c.State == "done" || c.State == "failed" || c.State == "stopped" {
			continue
		}
		key := c.Key
		if key == "" {
			key = fmt.Sprint(i)
		}
		if c.Started <= 0 {
			if at, ok := t.seen[key]; ok {
				c.Started = at
			} else {
				c.Started = now
			}
		}
		t.seen[key] = c.Started
	}
}

func subMain(t *ToolRow) string {
	v := t.subView()
	switch {
	case v.Background:
		return "background " + shortID(v.RunID)
	case t.str("workflow") != "":
		return t.str("workflow")
	case t.args["workflowScript"] != nil || t.args["workflowScriptPath"] != nil || v.Mode == "workflow":
		return "workflow · " + childCount(len(v.Children))
	case t.str("action") != "":
		return t.str("action") + " " + t.firstStr("agent", "id", "runId")
	}
	task := strings.Join(strings.Fields(t.str("task")), " ")
	if a := t.str("agent"); a != "" {
		if task == "" {
			return a
		}
		return a + ": " + ansi.Truncate(task, 50, "…")
	}
	return ""
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func subBody(t *ToolRow, c bodyCtx) toolBody {
	v := t.subView()
	now := time.Time{}
	if t.clock != nil && t.clock.Now != nil {
		now = t.clock.Now()
	}
	compact := len(v.Children) > 4 || (t.clock != nil && t.clock.Density == Compact)
	style := func(state, s string) string {
		switch state {
		case "failed":
			return c.st.Err.Render(s)
		case "attention":
			return c.st.Warn.Render(s)
		case "done":
			return c.st.Subtle.Render(s)
		case "queued", "stopped":
			return c.st.Muted.Render(s)
		}
		return c.st.Base.Render(s)
	}
	var lines []string
	if w := waitingLine(v, now); w != "" {
		spin := ""
		if t.clock != nil {
			spin = " " + t.clock.Spinner()
		}
		lines = append(lines, c.st.Info.Render(cut(w+spin, max(c.width, 1))))
	}
	for _, ch := range v.Children {
		for _, ln := range ChildCard(ch, max(c.width, 1), now, compact) {
			lines = append(lines, style(ch.State, ln))
		}
	}
	finished := t.Status >= ToolOK
	if !finished || c.want == 0 && len(lines) > 0 {
		// running rows and expanded rows list every child
	}
	extra := []string{}
	if finished {
		if v.Background {
			extra = append(extra, c.st.Info.Render("running in the background · "+shortID(v.RunID)))
		} else if s := v.summary(); s != "" && len(v.Children) > 1 {
			extra = append(extra, c.st.Muted.Render(s))
		}
	}
	if c.want == 0 && finished { // expanded: the full result under the children
		res := plainBody(t, bodyCtx{width: c.width, st: c.st, want: 0})
		all := append(append(lines, extra...), res.lines...)
		return toolBody{lines: all, total: len(all)}
	}
	all := append(lines, extra...)
	total := len(all)
	if finished {
		if res := nonEmptyLines(t.result); len(res) > 0 {
			total += len(res) // the result stays behind the expand hint
		}
	}
	if c.want > 0 && len(all) > c.want {
		all = all[:c.want]
	}
	return toolBody{lines: all, total: total}
}

func init() {
	registry["subagent"] = toolRenderer{
		main: subMain,
		skip: []string{"agent", "task", "async", "workflowScript", "workflowScriptPath", "workflow", "args", "context", "model", "action", "id", "runId", "isolation", "baseRef", "cwd", "chatProgress", "mission", "timeoutMs", "maxRuntimeMs", "agentScope"},
		body: subBody,
	}
}

func childCount(n int) string {
	if n == 1 {
		return "1 child"
	}
	return fmt.Sprintf("%d children", n)
}
