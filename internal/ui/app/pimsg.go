package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
)

// piMessage is the part of a Pi message creampi renders.
type piMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	Command    string          `json:"command"`
	Output     string          `json:"output"`
	ExitCode   int             `json:"exitCode"`
	Cancelled  bool            `json:"cancelled"`
	Exclude    bool            `json:"excludeFromContext"`
	CustomType string          `json:"customType"`
	Display    *bool           `json:"display"`
	Timestamp  int64           `json:"timestamp"`
	Model      string          `json:"model"`
	Provider   string          `json:"provider"`
	StopReason string          `json:"stopReason"`

	ToolCallID   string          `json:"toolCallId"`
	IsError      bool            `json:"isError"`
	DurationMs   *int64          `json:"durationMs"`
	Details      json.RawMessage `json:"details"`
	ErrorMessage string          `json:"errorMessage"`
	Summary      string          `json:"summary"`
	TokensBefore int             `json:"tokensBefore"`
}

// textOf joins the text blocks of a content field (a string or a block list).
func textOf(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// itemFactory carries what history items need to be built.
type itemFactory struct {
	md    *render.Markdown
	th    *thumbs
	clock *chat.Clock
	hl    *render.Highlighter
}

// itemFor converts one non-assistant message to a chat item, or nil if it has
// no visible part (system prompts, tool results and assistant messages are
// handled by the stream and history code).
func itemFor(id string, m piMessage, f *itemFactory) chat.Item {
	switch m.Role {
	case "user":
		if t := textOf(m.Content); strings.TrimSpace(t) != "" {
			u := chat.NewUser(id, t)
			if m.Timestamp > 0 {
				u.WithTime(time.UnixMilli(m.Timestamp))
			}
			return u
		}
	case "bashExecution":
		return chat.NewBash(id, m.Command, m.Output, m.ExitCode, m.Cancelled, m.Exclude)
	case "custom":
		if m.Display != nil && *m.Display {
			text := textOf(m.Content)
			label, isErr := noticeLabel(m.CustomType, m.Details, text)
			return chat.NewNotice(customID(m), label, text, isErr)
		}
	case "compactionSummary":
		return chat.NewSummary(id, "compaction", chat.Tokens(m.TokensBefore)+" tokens summarised", m.Summary)
	case "branchSummary":
		return chat.NewSummary(id, "branch summary", "", m.Summary)
	}
	return nil
}

// itemsFromHistory converts get_messages data: assistant messages become
// thinking, text and tool rows; each tool result is attached to its row.
func itemsFromHistory(raw []json.RawMessage, base int, f *itemFactory) []chat.Item {
	var out []chat.Item
	rows := map[string]*chat.ToolRow{}
	for i, r := range raw {
		var m piMessage
		if json.Unmarshal(r, &m) != nil {
			continue
		}
		id := fmt.Sprintf("h%d", base+i)
		switch m.Role {
		case "assistant":
			for j, b := range blocksOf(m.Content) {
				bid := fmt.Sprintf("%s-%d", id, j)
				switch b.Type {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						a := chat.NewAssistantText(bid, f.md)
						a.Finish(b.Text)
						out = append(out, a)
					}
				case "thinking":
					if strings.TrimSpace(b.Thinking) != "" {
						out = append(out, chat.NewThoughtDone(bid, f.clock, b.Thinking))
					}
				case "toolCall":
					row := chat.NewToolRow(b.ID, b.Name, f.clock, f.hl)
					row.SetArgs(b.Args)
					row.Start()
					row.End("no result recorded", true, -1, nil)
					rows[b.ID] = row
					out = append(out, row)
				}
			}
			if m.ErrorMessage != "" {
				out = append(out, chat.NewNotice(id+"-err", "error", m.ErrorMessage, true))
			}
			if endsReply(m) {
				out = append(out, chat.NewReplyRule(id+"-rule", m.Model, m.Provider, -1))
			}
		case "toolResult":
			if row := rows[m.ToolCallID]; row != nil {
				dur := int64(-1)
				if m.DurationMs != nil {
					dur = *m.DurationMs
				}
				row.End(textOf(m.Content), m.IsError, dur, m.Details)
			}
			out = append(out, imageItemsOf(id, m.Content, f.th)...)
		default:
			if it := itemFor(id, m, f); it != nil {
				out = append(out, it)
			}
			if m.Role == "user" {
				out = append(out, imageItemsOf(id, m.Content, f.th)...)
			}
		}
	}
	return out
}

// endsReply is true for an assistant message that finishes a reply: it stopped on
// its own, and did not stop to call a tool, fail or get aborted.
func endsReply(m piMessage) bool {
	return m.Role == "assistant" && (m.StopReason == "stop" || m.StopReason == "length")
}
