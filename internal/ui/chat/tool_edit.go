package chat

import "fmt"

// editSummary is "+N −M" for the lines a call adds and removes, and "new file" for
// a write to a file that did not exist.
func editSummary(t *ToolRow) (string, bool) {
	if t.Status == ToolError {
		return "", false
	}
	lines := editDiff(t)
	if len(lines) == 0 {
		return "", false
	}
	add, del := diffCounts(lines)
	s := fmt.Sprintf("+%d −%d", add, del)
	if t.partial {
		return "pending · " + s, false
	}
	if t.Name == "write" && t.before.known && !t.before.existed {
		s = "new file · " + s
	}
	return s, false
}

func init() {
	registry["write"] = toolRenderer{
		main:    func(t *ToolRow) string { return t.str("path") },
		skip:    []string{"path", "content"},
		summary: editSummary,
		body: func(t *ToolRow, c bodyCtx) toolBody {
			if t.Status == ToolError {
				return plainBody(t, c)
			}
			if len(writeDiff(t)) == 0 {
				return codeBody(t.str("content"), t.str("path"), c)
			}
			return editBody(t, c)
		},
		kind: kindEdit,
	}
	registry["edit"] = toolRenderer{
		main:    func(t *ToolRow) string { return t.str("path") },
		skip:    []string{"path", "edits", "oldText", "newText"},
		summary: editSummary,
		body:    editBody,
		kind:    kindEdit,
	}
}
