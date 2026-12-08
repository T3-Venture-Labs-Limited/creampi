// Package vimkeys turns the keys pressed in the chat into the vim-style actions they mean. It is
// pure: it knows nothing about the transcript, only which keys finish a command and which start
// a longer one (g, z, y and ctrl+w), so the chat applies the result and the grammar is tested on
// its own.
package vimkeys

// Action is what a key, or a short run of keys, asks for.
type Action int

const (
	None Action = iota // nothing yet: the key started a longer command, or it means nothing here

	// motions
	Left
	Down
	Up
	Right
	WordForward  // w
	WordBack     // b
	LineStart    // 0
	LineEnd      // $
	FirstLine    // gg
	LastLine     // G
	HalfPageDown // ctrl+d
	HalfPageUp   // ctrl+u
	PageDown     // pgdown
	PageUp       // pgup
	NextItem     // J: the first line of the next message or tool row
	PrevItem     // K
	NextText     // ): the next piece of text: a prompt, a note or an answer
	PrevText     // (
	NextAnswer   // ]: the next prompt or answer, notes skipped
	PrevAnswer   // [
	NextPrompt   // }: the next prompt
	PrevPrompt   // {

	// selection and yank
	Visual        // v
	VisualLine    // V
	YankSelection // y while selecting
	YankLine      // yy
	YankParagraph // yip
	YankItem      // Y: the whole message or tool row under the cursor

	// everything else
	ToggleFold  // space: expand or collapse the item under the cursor
	ExpandAll   // zR
	CollapseAll // zM
	Open        // o: a picture, a link, a file or the tool row's file
	OpenLink    // gx: only a link
	OpenFile    // gf: only a file or a folder
	OpenList    // O: everything in the message or tool row, to choose from
	OpenPopup   // enter, p: the message or tool row under the cursor in a window of its own
	Outline     // gO: a list of the conversation's prompts and answers
	Annotate    // ga: score, comment on or queue the Langfuse trace of the turn
	ToEditor    // i, a
	Escape      // esc with nothing pending: cancel a selection, or leave the chat
	FocusRight  // ctrl+w l: the sidebar, or the header's details panel
	FocusLeft   // ctrl+w h
)

var names = map[Action]string{
	None: "none", Left: "left", Down: "down", Up: "up", Right: "right", WordForward: "word-forward", WordBack: "word-back",
	LineStart: "line-start", LineEnd: "line-end", FirstLine: "first-line", LastLine: "last-line",
	HalfPageDown: "half-page-down", HalfPageUp: "half-page-up", PageDown: "page-down", PageUp: "page-up",
	NextItem: "next-item", PrevItem: "prev-item", NextText: "next-text", PrevText: "prev-text", NextAnswer: "next-answer",
	PrevAnswer: "prev-answer", NextPrompt: "next-prompt", PrevPrompt: "prev-prompt", Outline: "outline", Annotate: "annotate", Visual: "visual", VisualLine: "visual-line",
	YankSelection: "yank-selection", YankLine: "yank-line", YankParagraph: "yank-paragraph", YankItem: "yank-item",
	ToggleFold: "toggle-fold", ExpandAll: "expand-all", CollapseAll: "collapse-all", Open: "open", OpenLink: "open-link", OpenFile: "open-file", OpenList: "open-list", OpenPopup: "open-popup",
	ToEditor: "to-editor", Escape: "escape", FocusRight: "focus-right", FocusLeft: "focus-left",
}

func (a Action) String() string { return names[a] }

// IsMotion says the action moves the cursor (and so extends a selection).
func (a Action) IsMotion() bool { return a >= Left && a <= PrevPrompt }

// Result is what one key did.
type Result struct {
	Act Action
	// Pending is true when the key started a longer command and more keys are expected.
	Pending bool
	// Dropped is true when the key did not complete the command it followed: the whole run is
	// forgotten and nothing happens.
	Dropped bool
}

// Parser holds the keys of a command that is not finished.
type Parser struct {
	// Selecting says a visual selection is active: y then yanks it at once, and the motions
	// extend it.
	Selecting bool
	pending   string
}

// Pending is the keys typed so far toward a longer command ("g", "y", "yi", "z", "ctrl+w").
func (p *Parser) Pending() string { return p.pending }

// Reset forgets a half-typed command.
func (p *Parser) Reset() { p.pending = "" }

// Key takes one key, in Bubble Tea's names ("j", "ctrl+d", "esc", "space", ...).
func (p *Parser) Key(k string) Result {
	if p.pending != "" {
		return p.second(k)
	}
	switch k {
	case "h", "left":
		return Result{Act: Left}
	case "j", "down":
		return Result{Act: Down}
	case "k", "up":
		return Result{Act: Up}
	case "l", "right":
		return Result{Act: Right}
	case "w":
		return Result{Act: WordForward}
	case "b":
		return Result{Act: WordBack}
	case "0", "home":
		return Result{Act: LineStart}
	case "$", "end":
		return Result{Act: LineEnd}
	case "G":
		return Result{Act: LastLine}
	case "ctrl+d":
		return Result{Act: HalfPageDown}
	case "ctrl+u":
		return Result{Act: HalfPageUp}
	case "pgdown":
		return Result{Act: PageDown}
	case "pgup":
		return Result{Act: PageUp}
	case "J":
		return Result{Act: NextItem}
	case "K":
		return Result{Act: PrevItem}
	case ")":
		return Result{Act: NextText}
	case "(":
		return Result{Act: PrevText}
	case "]":
		return Result{Act: NextAnswer}
	case "[":
		return Result{Act: PrevAnswer}
	case "}":
		return Result{Act: NextPrompt}
	case "{":
		return Result{Act: PrevPrompt}
	case "v":
		return Result{Act: Visual}
	case "V":
		return Result{Act: VisualLine}
	case "Y":
		return Result{Act: YankItem}
	case "space", " ":
		return Result{Act: ToggleFold}
	case "enter":
		return Result{Act: OpenPopup}
	case "o":
		return Result{Act: Open}
	case "O":
		return Result{Act: OpenList}
	case "p":
		return Result{Act: OpenPopup}
	case "i", "a":
		return Result{Act: ToEditor}
	case "esc":
		return Result{Act: Escape}
	case "y":
		if p.Selecting {
			return Result{Act: YankSelection}
		}
		p.pending = "y"
		return Result{Pending: true}
	case "g", "z", "ctrl+w":
		p.pending = k
		return Result{Pending: true}
	}
	return Result{}
}

// second takes the key that follows a prefix.
func (p *Parser) second(k string) Result {
	prefix := p.pending
	p.pending = ""
	if k == "esc" { // cancels the half-typed command and stays where it is
		return Result{Dropped: true}
	}
	switch prefix + " " + k {
	case "g g":
		return Result{Act: FirstLine}
	case "g O":
		return Result{Act: Outline}
	case "g a":
		return Result{Act: Annotate}
	case "g x":
		return Result{Act: OpenLink}
	case "g f":
		return Result{Act: OpenFile}
	case "z R":
		return Result{Act: ExpandAll}
	case "z M":
		return Result{Act: CollapseAll}
	case "y y":
		return Result{Act: YankLine}
	case "y i":
		p.pending = "yi"
		return Result{Pending: true}
	case "yi p":
		return Result{Act: YankParagraph}
	case "ctrl+w l":
		return Result{Act: FocusRight}
	case "ctrl+w h":
		return Result{Act: FocusLeft}
	}
	return Result{Dropped: true}
}
