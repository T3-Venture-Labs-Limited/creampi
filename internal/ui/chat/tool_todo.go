package chat

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type todoTask struct {
	id      int
	subject string
	status  string
}

// todoTasks is the task list the todo tool reports in its details, without
// deleted tasks.
func todoTasks(t *ToolRow) []todoTask {
	raw, _ := t.details["tasks"].([]any)
	var out []todoTask
	for _, r := range raw {
		m, _ := r.(map[string]any)
		if m == nil {
			continue
		}
		st, _ := m["status"].(string)
		if st == "deleted" {
			continue
		}
		subj, _ := m["subject"].(string)
		id, _ := m["id"].(float64)
		out = append(out, todoTask{id: int(id), subject: subj, status: st})
	}
	return out
}

func todoMain(t *ToolRow) string {
	action := t.str("action")
	switch action {
	case "create":
		return "add " + t.str("subject")
	case "update":
		what := t.str("status")
		if id, ok := t.args["id"].(float64); ok {
			return fmt.Sprintf("#%d %s", int(id), what)
		}
		return what
	case "delete", "get":
		if id, ok := t.args["id"].(float64); ok {
			return fmt.Sprintf("%s #%d", action, int(id))
		}
	}
	return action
}

func todoSummary(t *ToolRow) (string, bool) {
	if t.Status < ToolOK || t.Status == ToolError {
		return "", false
	}
	tasks := todoTasks(t)
	if len(tasks) == 0 {
		return "", false
	}
	done := 0
	for _, k := range tasks {
		if k.status == "completed" {
			done++
		}
	}
	return fmt.Sprintf("%d/%d done", done, len(tasks)), false
}

// todoBody is the checklist as it stands after the call.
func todoBody(t *ToolRow, c bodyCtx) toolBody {
	if t.Status == ToolError {
		return plainBody(t, c)
	}
	tasks := todoTasks(t)
	if len(tasks) == 0 {
		return plainBody(t, c)
	}
	var all []string
	for _, k := range tasks {
		var mark, text string
		switch k.status {
		case "completed":
			mark = c.st.OK.Render("✓")
			text = c.st.Muted.Strikethrough(true).Render(k.subject)
		case "in_progress":
			mark = c.st.Primary.Render("●")
			text = c.st.Base.Render(k.subject)
		default:
			mark = c.st.Muted.Render("○")
			text = c.st.Subtle.Render(k.subject)
		}
		all = append(all, ansi.Truncate(mark+" "+c.st.Faint.Render(fmt.Sprintf("#%d", k.id))+" "+text, c.width, "…"))
	}
	return capLines(all, c.want, func(s string) string { return strings.TrimRight(s, " ") })
}

func init() {
	registry["todo"] = toolRenderer{
		main:    todoMain,
		skip:    []string{"action", "subject", "id", "status", "description", "activeForm", "blockedBy", "addBlockedBy", "removeBlockedBy", "owner", "metadata", "includeDeleted"},
		summary: todoSummary,
		body:    todoBody,
		kind:    kindOther,
	}
}
