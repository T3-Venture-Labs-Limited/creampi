package app

import "github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"

// ModeKind picks the colour of the mode block on the mode line.
type ModeKind int

const (
	KindInsert ModeKind = iota // the prompt has the keyboard
	KindNormal                 // the chat has it
	KindSide                   // the sidebar or the header's details panel
	KindSearch                 // text is being typed into a panel's search
	KindPanel                  // a panel owns the keyboard
	KindShell                  // an attached shell session or the /btw window
	KindVisual                 // a keyboard selection in the chat
	KindSecret                 // the prompt box is a secret field
)

// Mode is where the keyboard is: the capitals the mode block shows and its kind.
type Mode struct {
	Name string
	Kind ModeKind
}

// panelNames are the short names of the pickers, by the id the app keeps in m.picker.
// A picker that is not listed (an extension's dialog, a confirmation) is a DIALOG.
var panelNames = map[string]string{
	"model": "MODELS", "think": "THINKING", "theme": "THEMES",
	"sessions": "SESSIONS", "sessdel": "SESSIONS", "sessdelperm": "SESSIONS", "sessfork": "SESSIONS",
	"fork": "FORK", "tree": "TREE", "treesum": "TREE",
	"settings": "SETTINGS", "setsave": "SETTINGS", "setenum": "SETTINGS", "setview": "SETTINGS",
	"memsearch": "SETTINGS", "applywait": "SETTINGS", "pkglog": "SETTINGS",
	"worktrees": "WORKTREES", "wtdel": "WORKTREES", "wtmove": "WORKTREES", "wtwarn": "WORKTREES",
	"fleet": "FLEET", "fleetconfirm": "FLEET", "secrets": "SECRETS",
	"openspec": "OPENSPEC", "openlist": "OPEN", "context": "CONTEXT", "problems": "PROBLEMS", "notifications": "NOTIFICATIONS", "piupdate": "UPDATE", "health": "HEALTH", "outline": "OUTLINE", "prompthist": "HISTORY", "annotate": "ANNOTATE", "aninput": "ANNOTATE", "anenum": "ANNOTATE", "anqueue": "ANNOTATE", "skillcopy": "SETTINGS", "skillgit": "SETTINGS",
	"lens": "LENS", "lensrun": "LENS", "lensreport": "LENS",
	"loginfb": "LOGIN", "info": "INFO", "export": "EXPORT", "changelog": "CHANGELOG", "imgwarn": "IMAGE", "plainpi": "PLAIN PI",
}

// mode is derived from the state the app already keeps, never stored, so the mode line
// and the key overlay cannot disagree with where the keys go. The order is the order keys
// are routed in: a full-screen owner, then a dialog, then the focus.
func (m *Model) mode() Mode {
	switch {
	case m.sec.sf != nil:
		return Mode{"SECRET", KindSecret}
	case m.sh.view != nil:
		return Mode{"SHELL", KindShell}
	case m.btw != nil:
		return Mode{"BTW", KindShell}
	case m.insp != nil:
		return Mode{"FLEET", KindPanel}
	case m.dv != nil:
		if in := m.dv.input; in != nil {
			if in.kind == "note" {
				return Mode{"NOTE", KindSearch}
			}
			return Mode{"SEARCH", KindSearch}
		}
		return Mode{"DIFF", KindPanel}
	case m.pp != nil && m.pp.doc != nil:
		return Mode{"MEMORY", KindPanel}
	case m.pp != nil:
		return Mode{"MESSAGE", KindPanel}
	case m.us != nil:
		return Mode{"USAGE", KindPanel}
	case m.lg != nil:
		return Mode{"LOGIN", KindPanel}
	}
	if top := m.dialogs.Top(); top != nil {
		if top.Searching {
			return Mode{"SEARCH", KindSearch}
		}
		switch {
		case m.extCur != nil:
			return Mode{"DIALOG", KindPanel}
		case m.palette:
			return Mode{"COMMANDS", KindPanel}
		}
		if name, ok := panelNames[m.picker]; ok {
			return Mode{name, KindPanel}
		}
		return Mode{"DIALOG", KindPanel}
	}
	switch m.focus {
	case keys.Chat:
		switch m.visual {
		case visualChar:
			return Mode{"VISUAL", KindVisual}
		case visualLine:
			return Mode{"V-LINE", KindVisual}
		}
		return Mode{"NORMAL", KindNormal}
	case keys.Sidebar:
		return Mode{"SIDE", KindSide}
	}
	return Mode{"INSERT", KindInsert}
}
