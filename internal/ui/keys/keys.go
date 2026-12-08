// Package keys is the single key table for all creampi changes (design D7).
// Later changes add rows here instead of defining keys locally.
package keys

import (
	"charm.land/bubbles/v2/key"
)

// Focus says which part of the UI owns the keyboard.
type Focus int

const (
	Editor Focus = iota
	Chat
	Sidebar
	Dialog
)

func (f Focus) String() string { return [...]string{"editor", "chat", "sidebar", "dialog"}[f] }

// Action is a named key binding.
type Action struct {
	ID    string
	Keys  []string
	Key   string // label shown in help
	Desc  string
	Focus []Focus // where it applies; empty = everywhere
}

func (a Action) binding() key.Binding {
	return key.NewBinding(key.WithKeys(a.Keys...), key.WithHelp(a.Key, a.Desc))
}

// Table is every binding. Order is the help order.
func Table() []Action {
	return []Action{
		{ID: "focus.chat", Keys: []string{"tab"}, Key: "tab", Desc: "focus chat", Focus: []Focus{Editor}},
		{ID: "focus.editor", Keys: []string{"tab", "esc", "i", "a"}, Key: "tab", Desc: "focus editor (esc first cancels a selection)", Focus: []Focus{Chat}},
		{ID: "palette", Keys: []string{"ctrl+p"}, Key: "ctrl+p", Desc: "commands"},
		{ID: "models", Keys: []string{"ctrl+l"}, Key: "ctrl+l", Desc: "models", Focus: []Focus{Editor, Chat}},
		{ID: "sessions", Keys: []string{"ctrl+s"}, Key: "ctrl+s", Desc: "sessions", Focus: []Focus{Editor, Chat}},
		{ID: "fleet", Keys: []string{"ctrl+f"}, Key: "ctrl+f", Desc: "subagent fleet", Focus: []Focus{Editor, Chat}},
		{ID: "layout", Keys: []string{"ctrl+b"}, Key: "ctrl+b", Desc: "sidebar / header", Focus: []Focus{Editor, Chat}},
		{ID: "btw", Keys: []string{"alt+b"}, Key: "alt+b", Desc: "side question (btw)", Focus: []Focus{Editor, Chat}},
		{ID: "shell.attach", Keys: []string{"ctrl+o"}, Key: "ctrl+o", Desc: "attach to a shell session", Focus: []Focus{Editor, Chat}},
		{ID: "shell.spawn", Keys: []string{"alt+shift+p"}, Key: "alt+shift+p", Desc: "spawn an agent", Focus: []Focus{Editor, Chat}},
		{ID: "thinking", Keys: []string{"ctrl+t"}, Key: "ctrl+t", Desc: "thinking", Focus: []Focus{Editor, Chat}},
		{ID: "details", Keys: []string{"ctrl+d"}, Key: "ctrl+d", Desc: "details (header layout)", Focus: []Focus{Editor, Sidebar}},
		{ID: "details.focus", Keys: []string{"alt+d"}, Key: "alt+d", Desc: "the keyboard to the details: the sidebar, or the panel", Focus: []Focus{Editor}},
		{ID: "help.more", Keys: []string{"ctrl+/", "ctrl+_", "ctrl+7"}, Key: "ctrl+/", Desc: "the keys of this place"},
		{ID: "help", Keys: []string{"f1"}, Key: "f1", Desc: "the keys of this place (the same as ctrl+/)"},
		{ID: "secret.open", Keys: []string{"alt+s"}, Key: "alt+s", Desc: "enter the secret the agent asked for", Focus: []Focus{Editor, Chat}},
		{ID: "prompt.history", Keys: []string{"ctrl+r"}, Key: "ctrl+r", Desc: "search the prompts you typed before", Focus: []Focus{Editor}},
		{ID: "editor.external", Keys: []string{"alt+e"}, Key: "alt+e", Desc: "edit the prompt in your editor", Focus: []Focus{Editor}},
		{ID: "image.paste", Keys: []string{"ctrl+v"}, Key: "ctrl+v", Desc: "paste image", Focus: []Focus{Editor}},
		{ID: "settings", Keys: []string{"f2"}, Key: "f2", Desc: "settings"},
		{ID: "quit", Keys: []string{"ctrl+c"}, Key: "ctrl+c", Desc: "clear / quit (twice)", Focus: []Focus{Editor}},

		{ID: "submit", Keys: []string{"enter"}, Key: "enter", Desc: "send", Focus: []Focus{Editor}},
		{ID: "newline", Keys: []string{"ctrl+j"}, Key: "ctrl+j", Desc: "newline", Focus: []Focus{Editor}},

		{ID: "chat.move", Keys: []string{"h", "j", "k", "l", "left", "down", "up", "right"}, Key: "h j k l", Desc: "move the cursor over the text", Focus: []Focus{Chat}},
		{ID: "chat.word", Keys: []string{"w", "b"}, Key: "w/b", Desc: "next / previous word", Focus: []Focus{Chat}},
		{ID: "chat.line", Keys: []string{"0", "$"}, Key: "0/$", Desc: "start / end of the line", Focus: []Focus{Chat}},
		{ID: "chat.ends", Keys: []string{"gg", "G"}, Key: "gg/G", Desc: "top / bottom (G follows new output)", Focus: []Focus{Chat}},
		{ID: "chat.half", Keys: []string{"ctrl+d", "ctrl+u", "pgdown", "pgup"}, Key: "ctrl+d/u", Desc: "half a page down / up (pgdn/pgup: a whole page)", Focus: []Focus{Chat}},
		{ID: "chat.items", Keys: []string{"J", "K"}, Key: "J/K", Desc: "next / previous message or tool row", Focus: []Focus{Chat}},
		{ID: "chat.jump", Keys: []string{"]", "[", ")", "(", "}", "{"}, Key: "] [ ) ( } {", Desc: "next / previous prompt or answer · any text · prompt", Focus: []Focus{Chat}},
		{ID: "chat.outline", Keys: []string{"gO", "ga"}, Key: "gO ga", Desc: "outline of the conversation · annotate the turn's trace", Focus: []Focus{Chat}},
		{ID: "chat.visual", Keys: []string{"v", "V"}, Key: "v/V", Desc: "select by character / by line (esc cancels)", Focus: []Focus{Chat}},
		{ID: "chat.yank", Keys: []string{"y"}, Key: "y", Desc: "copy the selection; yy a line, yip a paragraph", Focus: []Focus{Chat}},
		{ID: "chat.yankitem", Keys: []string{"Y"}, Key: "Y", Desc: "copy the whole message or tool row", Focus: []Focus{Chat}},
		{ID: "chat.expand", Keys: []string{"space"}, Key: "space", Desc: "expand or fold the row under the cursor", Focus: []Focus{Chat}},
		{ID: "chat.expandall", Keys: []string{"zR", "zM"}, Key: "zR/zM", Desc: "expand every tool row / fold them all", Focus: []Focus{Chat}},
		{ID: "chat.popup", Keys: []string{"enter", "p"}, Key: "enter", Desc: "open the message or tool row in a window of its own", Focus: []Focus{Chat}},
		{ID: "chat.open", Keys: []string{"o", "gx", "gf", "O"}, Key: "o gx gf O", Desc: "open what is under the cursor · a link · a file · choose", Focus: []Focus{Chat}},
		{ID: "chat.sidebar", Keys: []string{"ctrl+w l", "alt+d"}, Key: "alt+d", Desc: "go to the sidebar, or the details panel (also ctrl+w l)", Focus: []Focus{Chat}},
		{ID: "sidebar.back", Keys: []string{"h", "esc", "alt+d", "ctrl+w h"}, Key: "h", Desc: "back to where the keyboard was (alt+d, esc)", Focus: []Focus{Sidebar}},
		{ID: "sidebar.open", Keys: []string{"j", "k", "enter"}, Key: "j/k enter", Desc: "move · open its full view", Focus: []Focus{Sidebar}},
		{ID: "shell.dismiss", Keys: []string{"x"}, Key: "x", Desc: "end a shell session (on a Shells entry)", Focus: []Focus{Sidebar}},
		{ID: "shell.takeover", Keys: []string{"T"}, Key: "T", Desc: "take over a shell session", Focus: []Focus{Sidebar}},
		{ID: "sidebar.editor", Keys: []string{"tab"}, Key: "tab", Desc: "focus editor", Focus: []Focus{Sidebar}},
		{ID: "chat.help", Keys: []string{"?"}, Key: "?", Desc: "the keys of this place", Focus: []Focus{Chat, Sidebar}},

		{ID: "dialog.pick", Keys: []string{"j", "k", "down", "up"}, Key: "j/k", Desc: "move", Focus: []Focus{Dialog}},
		{ID: "dialog.tabs", Keys: []string{"h", "l", "tab", "shift+tab"}, Key: "h/l", Desc: "switch tab", Focus: []Focus{Dialog}},
		{ID: "dialog.jump", Keys: []string{"g", "G"}, Key: "g/G", Desc: "first / last row", Focus: []Focus{Dialog}},
		{ID: "dialog.page", Keys: []string{"ctrl+d", "ctrl+u"}, Key: "ctrl+d/u", Desc: "half a page", Focus: []Focus{Dialog}},
		{ID: "dialog.search", Keys: []string{"/"}, Key: "/", Desc: "search (esc keeps the filter, esc again clears it)", Focus: []Focus{Dialog}},
		{ID: "dialog.accept", Keys: []string{"enter"}, Key: "enter", Desc: "choose", Focus: []Focus{Dialog}},
		{ID: "dialog.close", Keys: []string{"esc"}, Key: "esc", Desc: "close", Focus: []Focus{Dialog}},

		{ID: "session.reopen", Keys: []string{"ctrl+r"}, Key: "ctrl+r", Desc: "re-open session (after an outside change)", Focus: []Focus{Editor, Chat}},
		{ID: "session.fork", Keys: []string{"ctrl+g"}, Key: "ctrl+g", Desc: "fork session (after an outside change)", Focus: []Focus{Editor, Chat}},

		{ID: "abort", Keys: []string{"esc"}, Key: "esc", Desc: "stop", Focus: []Focus{Editor, Chat}},
	}
}

// State is what the key overlay needs besides the place.
type State struct {
	KeyboardEnh bool // Shift+Enter is distinguishable (kitty keyboard)
	Outside     bool // the session file was changed by something else: ctrl+r and ctrl+g apply
}

func applies(a Action, f Focus) bool {
	for _, x := range a.Focus {
		if x == f {
			return true
		}
	}
	return false
}

// Row is one line of the key overlay.
type Row struct{ Key, Desc string }

// ForPlace lists the keys that work in one place (a focus), then the keys that work everywhere
// are available from Everywhere. The prompt's newline row names shift+enter where the terminal
// can tell it from Enter and ctrl+j otherwise.
func ForPlace(f Focus, s State) []Row {
	var own, shared []Row // keys only this place has first: they are what the overlay is for
	for _, a := range Table() {
		if !applies(a, f) {
			continue
		}
		if (a.ID == "session.reopen" || a.ID == "session.fork") && !s.Outside {
			continue // these two keys only mean something after an outside change
		}
		if a.ID == "prompt.history" && s.Outside {
			continue // ctrl+r re-opens the session then
		}
		if a.ID == "newline" && s.KeyboardEnh {
			a.Key = "shift+enter"
		}
		if len(a.Focus) == 1 {
			own = append(own, Row{a.Key, a.Desc})
		} else {
			shared = append(shared, Row{a.Key, a.Desc})
		}
	}
	return append(own, shared...)
}

// VisualRows are the keys that work while a selection is being made in the chat: its motions
// extend it, y copies it, and esc cancels it. They are not in the table (each is the chat's own
// key doing something else while selecting), so the overlay lists them here.
func VisualRows() []Row {
	return []Row{
		{"h j k l", "extend the selection"},
		{"w/b", "by word"},
		{"0/$", "to the start / end of the line"},
		{"gg/G", "to the top / bottom"},
		{"ctrl+d/u", "half a page down / up"},
		{"pgdn/pgup", "a page down / up"},
		{"J/K", "to the next / previous message"},
		{"] [ ) ( } {", "to the next / previous prompt or answer · text · prompt"},
		{"v/V", "switch to characters / lines; the same key ends it"},
		{"y", "copy the selection and end it"},
		{"Y", "copy the whole message or tool row instead"},
		{"esc", "cancel without copying"},
		{"i/a", "cancel and go to the prompt"},
	}
}

// Everywhere lists the keys that work wherever the keyboard is.
func Everywhere() []Row {
	var out []Row
	for _, a := range Table() {
		if len(a.Focus) == 0 {
			out = append(out, Row{a.Key, a.Desc})
		}
	}
	return out
}

// Full returns every binding that applies somewhere, grouped by focus, for the
// F1 / ? full help and the Keys tab.
func Full() [][]key.Binding {
	groups := map[Focus][]key.Binding{}
	var global []key.Binding
	for _, a := range Table() {
		if len(a.Focus) == 0 {
			global = append(global, a.binding())
			continue
		}
		for _, f := range a.Focus {
			groups[f] = append(groups[f], a.binding())
		}
	}
	out := [][]key.Binding{global}
	for _, f := range []Focus{Editor, Chat, Sidebar, Dialog} {
		if g := groups[f]; len(g) > 0 {
			out = append(out, g)
		}
	}
	return out
}
