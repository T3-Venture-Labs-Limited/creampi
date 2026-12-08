package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
)

// block is one content block of the assistant message being streamed.
type block struct {
	kind string // "text", "thinking", "toolCall"
	item chat.Item
	args string    // a tool call's arguments as streamed so far
	at   time.Time // when they were last shown
}

// previewEvery is the most often a tool call's half-written arguments are decoded
// and shown: deltas arrive far faster than anyone reads them.
const previewEvery = 60 * time.Millisecond

// toolCallBlock is the part of a toolCall content block we render.
type toolCallBlock struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// contentBlock decodes any assistant content block.
type contentBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Args     json.RawMessage `json:"arguments"`
}

func blocksOf(raw json.RawMessage) []contentBlock {
	var bs []contentBlock
	if json.Unmarshal(raw, &bs) != nil {
		return nil
	}
	return bs
}

// streamEvent handles the events that build the transcript while Pi runs:
// message_*, tool_execution_* and compaction. It reports whether it consumed
// the event.
func (m *Model) streamEvent(typ string, raw json.RawMessage) bool {
	if m.rebuilding && (typ == "message_start" || typ == "message_update" || typ == "message_end") {
		// get_messages is the truth for what already exists, but a message that
		// began after its snapshot was taken is only in these events: keep them,
		// and replay the ones the snapshot lacks when it arrives
		if len(m.evBuf) < maxBufferedEvents {
			m.evBuf = append(m.evBuf, bufferedEvent{typ, raw})
		}
		return true
	}
	switch typ {
	case "message_start":
		var e struct {
			Message piMessage `json:"message"`
		}
		if json.Unmarshal(raw, &e) != nil {
			return true
		}
		switch e.Message.Role {
		case "assistant":
			m.blocks = map[int]*block{}
			m.msgStart, m.msgOut = m.now(), 0
		case "user", "custom", "bashExecution":
			if it := itemFor(m.nextID("l"), e.Message, m.factory()); it != nil {
				if _, dup := m.list.Get(it.ID()); !dup { // custom messages have stable ids
					m.list.Append(it)
				}
			}
			m.subNoticeFailures(e.Message) // after the row: a toast is not shown over the start screen
			if e.Message.Role == "user" {
				for _, im := range imageItemsOf(m.nextID("i"), e.Message.Content, m.th) {
					m.list.Append(im)
				}
			}
		}
	case "message_update":
		m.messageUpdate(raw)
	case "message_end":
		var e struct {
			Message piMessage `json:"message"`
		}
		if json.Unmarshal(raw, &e) != nil {
			return true
		}
		if e.Message.Role == "assistant" {
			m.endReplyRate(raw)
			m.statsDue = !m.rebuilding
			m.finishAssistant(e.Message)
			m.holdModelErr(e.Message)
		}
	case "tool_execution_start", "tool_execution_update", "tool_execution_end":
		m.toolEvent(typ, raw)
	case "compaction_start":
		m.compacting = true
	case "compaction_end":
		m.compacting = false
		var e struct {
			Result *struct {
				Summary      string `json:"summary"`
				TokensBefore int    `json:"tokensBefore"`
				After        int    `json:"estimatedTokensAfter"`
			} `json:"result"`
			Aborted      bool   `json:"aborted"`
			ErrorMessage string `json:"errorMessage"`
		}
		if json.Unmarshal(raw, &e) != nil {
			return true
		}
		switch {
		case e.Result != nil:
			m.compactions++
			m.titleWork = e.Result.Summary // piEventInner turns this into a command
			meta := fmt.Sprintf("%s → ~%s tokens", chat.Tokens(e.Result.TokensBefore), chat.Tokens(e.Result.After))
			m.list.Append(chat.NewSummary(m.nextID("c"), "compaction", meta, e.Result.Summary))
		case e.ErrorMessage != "":
			m.list.Append(chat.NewNotice(m.nextID("e"), "compaction failed", e.ErrorMessage, true))
			m.toast, m.toastKind = "compaction failed: "+e.ErrorMessage, "error"
		}
	default:
		return false
	}
	return true
}

func (m *Model) factory() *itemFactory {
	return &itemFactory{md: m.md, clock: m.clock, hl: m.hl, th: m.th}
}

func (m *Model) messageUpdate(raw json.RawMessage) {
	m.noteUsage(raw)
	var e struct {
		Ev struct {
			Type    string          `json:"type"`
			Index   int             `json:"contentIndex"`
			Delta   string          `json:"delta"`
			Content string          `json:"content"`
			ID      string          `json:"id"`
			Tool    string          `json:"toolName"`
			Call    json.RawMessage `json:"toolCall"`
		} `json:"assistantMessageEvent"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return
	}
	ev := e.Ev
	if m.blocks == nil {
		m.blocks = map[int]*block{}
	}
	switch ev.Type {
	case "text_start", "text_delta", "text_end":
		a := m.textBlock(ev.Index)
		switch ev.Type {
		case "text_delta":
			a.Append(ev.Delta)
		case "text_end":
			a.Finish(ev.Content)
		}
	case "thinking_start", "thinking_delta", "thinking_end":
		t := m.thinkingBlock(ev.Index)
		switch ev.Type {
		case "thinking_delta":
			t.Append(ev.Delta)
		case "thinking_end":
			t.Finish(ev.Content)
		}
	case "toolcall_start":
		m.toolRow(ev.ID, ev.Tool, ev.Index)
	case "toolcall_delta":
		if b := m.blocks[ev.Index]; b != nil && b.kind == "toolCall" {
			b.args += ev.Delta
			if row, ok := b.item.(*chat.ToolRow); ok && m.now().Sub(b.at) >= previewEvery {
				b.at = m.now()
				row.SetPartialArgs(b.args)
			}
		}
	case "toolcall_end":
		var tc toolCallBlock
		if json.Unmarshal(ev.Call, &tc) == nil && tc.ID != "" {
			row := m.toolRow(tc.ID, tc.Name, ev.Index)
			row.SetArgs(tc.Arguments)
			m.noteFile(tc.Name, tc.Arguments)
			m.noteBefore(row, tc.Name, tc.Arguments)
		}
	default:
		return
	}
	m.list.Changed()
}

func (m *Model) textBlock(idx int) *chat.AssistantText {
	if b := m.blocks[idx]; b != nil {
		if a, ok := b.item.(*chat.AssistantText); ok {
			return a
		}
	}
	a := chat.NewAssistantText(m.nextID("l"), m.md).WithClock(m.clock)
	m.blocks[idx] = &block{kind: "text", item: a}
	m.list.Append(a)
	return a
}

func (m *Model) thinkingBlock(idx int) *chat.Thinking {
	if b := m.blocks[idx]; b != nil {
		if t, ok := b.item.(*chat.Thinking); ok {
			return t
		}
	}
	t := chat.NewThinking(m.nextID("k"), m.clock)
	m.blocks[idx] = &block{kind: "thinking", item: t}
	m.list.Append(t)
	return t
}

// toolRow finds or creates the row for a call. idx < 0 means it is not tied to
// a content block (nested calls).
func (m *Model) toolRow(id, name string, idx int) *chat.ToolRow {
	if it, ok := m.list.Get("t:" + id); ok {
		if r, ok := it.(*chat.ToolRow); ok {
			if idx >= 0 && m.blocks != nil {
				m.blocks[idx] = &block{kind: "toolCall", item: r}
			}
			return r
		}
	}
	r := chat.NewToolRow(id, name, m.clock, m.hl)
	if idx >= 0 && m.blocks != nil {
		m.blocks[idx] = &block{kind: "toolCall", item: r}
	}
	m.list.Append(r)
	m.openTools[id] = r
	return r
}

// finishAssistant makes the transcript match Pi's final message exactly.
func (m *Model) finishAssistant(msg piMessage) {
	if m.blocks == nil {
		m.blocks = map[int]*block{}
	}
	for i, b := range blocksOf(msg.Content) {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) == "" && m.blocks[i] == nil {
				continue
			}
			m.textBlock(i).Finish(b.Text)
		case "thinking":
			if strings.TrimSpace(b.Thinking) == "" && m.blocks[i] == nil {
				continue
			}
			m.thinkingBlock(i).Finish(b.Thinking)
		case "toolCall":
			if b.ID != "" {
				m.toolRow(b.ID, b.Name, i).SetArgs(b.Args)
			}
		}
	}
	// a block that never got a text_end/thinking_end still ends with the message
	for _, b := range m.blocks {
		switch it := b.item.(type) {
		case *chat.Thinking:
			it.Finish("")
		}
	}
	if msg.ErrorMessage != "" {
		m.list.Append(chat.NewNotice(m.nextID("e"), "error", msg.ErrorMessage, true))
	}
	if endsReply(msg) {
		took := time.Duration(-1)
		if !m.runStart.IsZero() {
			took = m.now().Sub(m.runStart)
		}
		m.list.Append(chat.NewReplyRule(m.nextID("r"), msg.Model, msg.Provider, took))
	}
	m.blocks = nil
	m.list.Changed()
}

func (m *Model) toolEvent(typ string, raw json.RawMessage) {
	var e struct {
		CallID     string          `json:"toolCallId"`
		Name       string          `json:"toolName"`
		Args       json.RawMessage `json:"args"`
		Partial    *toolResult     `json:"partialResult"`
		Result     *toolResult     `json:"result"`
		IsError    bool            `json:"isError"`
		DurationMs *int64          `json:"durationMs"`
	}
	if json.Unmarshal(raw, &e) != nil || e.CallID == "" {
		return
	}
	r := m.toolRow(e.CallID, e.Name, -1)
	m.noteFile(e.Name, e.Args)
	if len(e.Args) > 0 {
		r.SetArgs(e.Args)
	}
	switch typ {
	case "tool_execution_start":
		r.Start()
	case "tool_execution_update":
		r.Start()
		if e.Partial != nil {
			r.Partial(e.Partial.text())
			r.PartialDetails(e.Partial.Details)
		}
	case "tool_execution_end":
		text, details := "", json.RawMessage(nil)
		if e.Result != nil {
			text, details = e.Result.text(), e.Result.Details
		}
		dur := int64(-1)
		if e.DurationMs != nil {
			dur = *e.DurationMs
		}
		r.End(text, e.IsError, dur, details)
		delete(m.openTools, e.CallID)
		m.subToolFailures(e.Name, details)
		if e.Result != nil {
			raw, _ := json.Marshal(e.Result.Content)
			for _, im := range imageItemsOf("tr"+e.CallID, raw, m.th) {
				if _, dup := m.list.Get(im.ID()); !dup {
					m.list.Append(im)
				}
			}
		}
	}
	m.list.Changed()
}

// toolResult is a tool's result payload.
type toolResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
		Data string `json:"data"`
		Mime string `json:"mimeType"`
	} `json:"content"`
	Details json.RawMessage `json:"details"`
}

func (r *toolResult) text() string {
	var parts []string
	for _, c := range r.Content {
		if c.Type == "text" {
			parts = append(parts, c.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// settle runs when Pi stops: anything still animating (an aborted tool call, a
// thinking block that never ended) is closed so no spinner outlives the run.
func (m *Model) settle() {
	for id, r := range m.openTools {
		r.End("interrupted", true, -1, nil)
		delete(m.openTools, id)
	}
	for _, b := range m.blocks {
		if t, ok := b.item.(*chat.Thinking); ok {
			t.Finish("")
		}
	}
	m.blocks = nil
	m.list.Changed()
}

// maxBufferedEvents bounds the events kept while history loads.
const maxBufferedEvents = 20000

// bufferedEvent is a message event that arrived while the history was loading.
type bufferedEvent struct {
	typ string
	raw json.RawMessage
}

// messageStamp reads the creation time Pi puts on every message (ms), which
// identifies a message in an event and in get_messages alike.
func messageStamp(raw json.RawMessage) int64 {
	var e struct {
		Timestamp int64 `json:"timestamp"`
		Message   struct {
			Timestamp int64 `json:"timestamp"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return 0
	}
	if e.Message.Timestamp != 0 {
		return e.Message.Timestamp
	}
	return e.Timestamp
}

// replayBuffered ends a rebuild: the events that arrived while history loaded are
// handled now, except those for messages the snapshot already holds.
func (m *Model) replayBuffered(snapshot []json.RawMessage) {
	buf := m.evBuf
	m.evBuf = nil
	if len(buf) == 0 {
		return
	}
	seen := map[int64]bool{}
	for _, r := range snapshot {
		if ts := messageStamp(r); ts != 0 {
			seen[ts] = true
		}
	}
	var cur int64
	for _, ev := range buf {
		ts := messageStamp(ev.raw)
		if ev.typ == "message_start" {
			cur = ts
		} else if ts == 0 {
			ts = cur // updates and ends of the message that started last
		}
		if ts != 0 && seen[ts] {
			continue
		}
		m.streamEvent(ev.typ, ev.raw)
	}
}
