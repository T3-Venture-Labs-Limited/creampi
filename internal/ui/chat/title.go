package chat

import "strings"

// Title names an item for a window that shows it alone: a tool call as "bash seq 1 40" or
// "read /path/file", a message as who wrote it.
func Title(it Item) string {
	switch v := it.(type) {
	case *ToolRow:
		main := ""
		if r := v.renderer(); r.main != nil {
			main = strings.TrimSpace(r.main(v))
		}
		if main == "" {
			main = v.Path()
		}
		main = strings.Join(strings.Fields(main), " ")
		if v.renderer().bare && main != "" { // bash's own text ("$ seq 1 40") already says what it is
			return main
		}
		return strings.TrimSpace(v.Name + " " + main)
	case *TextItem:
		if v.User {
			return "Your message"
		}
		return "Reply"
	case *AssistantText:
		return "Reply"
	case *Thinking:
		return "Thinking"
	case *Notice:
		return "Notice"
	case *TurnSummary:
		return "Tool calls"
	case *TurnFiles:
		return "Files changed"
	case *Bash:
		return "Command"
	}
	return "Message"
}
