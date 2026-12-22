// Package app is the single top-level Bubble Tea model (design D4/D7). Every
// other UI piece is a plain struct the model calls; only this type takes part
// in the message loop.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/btw"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/clip"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/debuglog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/doctor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/health"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/images"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/langfuse"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/lens"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/packages"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/rpc"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/sessionwatch"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/snapshot"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/subagents"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/chat"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/dialog"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/editor"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/keys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/layout"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/logo"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/render"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/sidebar"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/theme"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/ui/vimkeys"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/worktree"
)

// Region draws one screen region into exactly rect-sized text.
type Region func(r image.Rectangle) string

// crashLines is how many of Pi's last stderr lines the chat shows after a crash.
const crashLines = 20

// CrashInfo describes an unexpected Pi exit.
type CrashInfo struct {
	Err    error
	Stderr []string
}

// Messages the model receives besides Bubble Tea's own.
type (
	// NoticeMsg is a startup problem Pi reported on stderr, or one creampi found itself.
	// It becomes a notice once: the same text again (after a reload) is not repeated.
	NoticeMsg struct{ Level, Text string }
	// PiEvent is one record from Pi's stdout (not a response).
	PiEvent struct{ Rec rpc.Record }
	// CrashMsg reports that Pi exited unexpectedly.
	CrashMsg CrashInfo

	historyMsg struct{ msgs []json.RawMessage }
	stateMsg   struct{ model, cwd string }
	errMsg     struct {
		what string
		err  error
	}
	bashDoneMsg struct {
		cmd     string
		res     rpc.BashResult
		exclude bool
		err     error
	}
	restartedMsg struct{ err error }
	// outside-write detector (design D9)
	watchReady struct {
		gen int
		w   *sessionwatch.Watcher
		err error
	}
	watchTick   struct{ gen int }
	watchResult struct {
		gen     int
		foreign []string
		err     error
	}
	switchedMsg struct {
		what string
		err  error
	}
	savingMsg   struct{}
	toastExpire struct{ id int }
	copiedMsg   struct {
		how   clip.Method
		text  string
		lines int // how many lines a yank copied, for the toast; 0 when not said
	}
	quitArmExpire struct{}
)

// Model is the root model.
type Model struct {
	th              *thumbs     // pictures currently uploaded to the terminal
	os              osState     // OpenSpec panel data
	sess            sessState   // session manager view state
	delTarget       pi.Summary  // the session a delete dialog asks about
	forkTarget      pi.Summary  // the session a fork prompt asks about
	renTarget       pi.Summary  // the session a rename prompt is for
	wt              wtState     // worktree dialog state
	lens            *lens.Store // pi-lens diagnostics
	lensCap         *lensCapture
	subs            subState // pi-subagents snapshot
	fleet           fleetState
	ctx             ctxState
	applying        applyState
	set             setState                                 // the Settings screen
	over            overrideState                            // session-only skill and memory switches
	modelPickFor    string                                   // "" switches the session model; "default" saves the choice as the default
	execEditor      func(path string) tea.Cmd                // replaces the real editor in tests
	argSource       CompletionSource                         // where command argument suggestions come from (nil: none)
	promptEditFile  string                                   // the temporary file the prompt is being edited in
	execPi          func(args []string, what string) tea.Cmd // replaces the hand-over to plain pi in tests
	piPath          string
	Trace           *debuglog.Log // UI timing; nil unless CREAMPI_TIMING=1
	keyAt           time.Time     // when the last key arrived, for the timing log
	pkg             pkgState
	mcp             mcpState
	mem             memState
	live            liveSettings
	sh              shellState
	btw             *btwState
	btwGen          int
	btwStart        func(btw.Options) (side, error) // replaces starting the side Pi, in tests
	stateDir        string
	factsSeq        int                                      // counts get_state refreshes
	liveFloor       int                                      // refreshes numbered up to this predate the last live setting change
	piEnv           []string                                 // environment for side Pis (nil: creampi's own)
	pkgStart        func(packages.Op) (*packages.Run, error) // replaces starting pi, in tests
	upi             piUpdate                                 // `/update pi` in progress
	home            string                                   // replaces the user's home folder in tests
	plainPiCmd      string
	resendOverrides func() tea.Cmd // re-sends session-only overrides after Apply or a restart
	lensGen         int
	lensReport      string
	wtList          []worktree.Worktree
	trash           pi.Trasher // nil: the system trash tool
	w, h            int
	editorRows      int
	queueRows       int
	statusRows      int
	compactions     int            // compactions in this session, shown on the mode line
	powerline       bool           // the mode line draws powerline glyphs between its segments (Appearance)
	vim             vimkeys.Parser // the chat's half-typed command (g, z, y, ctrl+w)
	visual          visualKind     // a keyboard selection in the chat: none, by character, by line
	sidebarShown    bool
	detailsOpen     bool
	detailsByFocus  bool                                   // the details panel was opened by moving focus to it, so leaving closes it
	profiles        []ProfileRef                           // the Pi profiles found when creampi started (never read again)
	hth             healthState                            // what the profile checks found
	ol              outlineState                           // the outline's own switch
	ph              promptHistState                        // the prompt history window
	an              annotateState                          // the annotate window
	lfSettings      func() (langfuse.Settings, error)      // a test's own Langfuse settings; nil reads them
	ntf             notifications                          // what Pi, extensions and creampi announced (/notifications)
	startNotes      []health.Notice                        // what extensions told creampi before the first turn
	turnSeen        bool                                   // a turn has started in this run: later notices are not start-up ones
	healthDoctor    func(agentDir string) []doctor.Finding // replaces doctor's checks, in tests
	skillCopy       *skillCopy                             // a copy waiting for its confirmation
	skillGit        *skillGit                              // a checkout update waiting for its confirmation
	glyphSet        string                                 // the icon set: unicode (the default) or nerd
	sideReturn      keys.Focus                             // where the keyboard was before the details had it: the prompt or the chat

	focus    keys.Focus
	working  bool // Pi is running a turn
	kbdEnh   bool // terminal reports Shift+Enter distinctly
	helpFull bool // F1 overlay open
	sec      secretState
	opn      openState // panes opened for files and links
	styles   theme.Styles

	be   Backend
	send func(tea.Msg) // Program.Send, set by main (nil in tests)
	md   *render.Markdown
	list *chat.List
	ed   *editor.Editor

	seq                          int            // unique item ids
	blocks                       map[int]*block // content blocks of the assistant message being streamed
	openTools                    map[string]*chat.ToolRow
	clock                        *chat.Clock
	clockGen                     int
	clockArmed                   bool
	frames                       int // animation frames processed (for the idle-cost test)
	hl                           *render.Highlighter
	copier                       clip.Copier
	setClip                      func(string) tea.Cmd // the terminal clipboard escape; replaced in tests
	bashActive                   bool
	toast                        string
	toastID                      int
	crash                        *CrashInfo
	watch                        *sessionwatch.Watcher
	watchGen                     int
	outside                      []string // foreign entry ids found in the session file; submitting is blocked
	histRaw                      []json.RawMessage
	histCount                    int
	histGen                      int
	insp                         *inspector                                   // the open subagent inspector, if any
	dv                           *diffViewer                                  // the open diff viewer, if any
	piVersionCheck               func() (installed, latest string, err error) // tests replace it
	piNewer, piHave, piAnnounced string                                       // a newer Pi: its version, ours, the one announced
	modelRef                     string                                       // the running model as provider/id
	titles                       titleState                                   // the short names creampi gives sessions
	titleCfg                     config.TitleConfig
	keepUI                       []string    // extensions whose own UI the user keeps (config extensions.keepUI)
	titleWork                    string      // a compaction summary waiting to be turned into a command
	updAnnounced                 int         // the update count the notice last named
	pickRows                     []modelInfo // the model behind each selectable row of the open model picker
	modelShowAll                 bool        // the model picker shows the providers it keeps out of the way
	modelCfg                     config.ModelPolicy
	wtCfg                        config.WorktreeConfig
	pp                           *popup                   // the open message pop-up, if any
	us                           *usageWin                // the open usage window, if any
	lg                           *loginWin                // the open sign-in window, if any
	loginFbKind                  string                   // "login" or "logout": which command the fallback dialog explains
	opener                       func(url string) tea.Cmd // opens an https address in the browser; tests replace it
	usageData                    map[string]*usageEntry   // what the usage window knows, kept for the session
	usageProvs                   []usageProv              // tests replace the providers the window asks
	DebugLog                     *debuglog.Log            // creampi's debug log; nil when there is none
	click                        lastClick                // the previous mouse click, for double-click
	press                        *heldButton              // the left button currently held, for text selection
	run                          clickRun                 // recent presses on one cell, for double and triple click
	mouseOn                      bool                     // capture the mouse (Appearance switch); false lets the terminal select text
	landMCP                      []string                 // MCP server names for the landing screen
	sessScan                     *sessScan                // session files still being read for the open browser
	rebuilding                   bool                     // history is loading: message events wait in evBuf until it arrives
	evBuf                        []bufferedEvent
	resetList                    bool // the next history replaces the transcript even if it is the same length
	quitArmed                    bool
	quitting                     bool
	saving                       bool
	model                        string
	cwd                          string

	// sidebar / model card
	modelName     string
	provider      string
	thinking      string
	sessionName   string
	percent       *float64
	ctxTokens     int
	hasTokens     bool
	cost          float64
	hasCost       bool
	boot          bootState                    // Pi is still starting (starting.go)
	snap          *snapshot.Tracker            // what shell commands change; nil: not looked at (tests)
	shellFiles    map[string][]chat.EditedFile // by call id, so a transcript read again keeps its diffs
	editPaths     []string                     // files edit and write touched since the last look: their rows show the diff already
	rate          tokenRateState               // the token rate on the mode line (tokenrate.go)
	statsSeq      int                          // the last stats refresh asked for
	statsDue      bool                         // an assistant reply just ended: refresh the context use
	statsShown    int                          // the newest stats refresh shown
	branch        string
	files         []string
	exts          []pi.Extension
	extErr        map[string]string
	extWarned     map[string]bool // extensions whose run-time error was announced in this session
	modelErr      *modelErr       // the turn's model error, announced when the run settles
	healthFile    string          // config healthFile: an outside health check's alerts, read at start
	later         []tea.Cmd       // commands raised while handling an event (toasts, desktop notifications), returned by Update
	skills        []string
	sideSel       int
	sideScroll    int
	statusKeys    []string
	statuses      map[string]string
	widgetKeys    []string
	widgets       map[string]widget
	windowTitle   string
	toastKind     string
	notifyOn      bool
	termProgress  bool // the terminal's own progress indicator says what the agent is doing
	progArmed     bool // its keep-alive redraw is due
	focusKnown    bool
	focused       bool
	runStart      time.Time
	matcher       *pi.Matcher
	now           func() time.Time
	ds            diffStats // the branch's diff counts
	dialogs       dialog.Stack
	extQ          []extAsk
	extCur        *extAsk
	extAnswered   map[string]bool
	graceUntil    time.Time
	palette       bool
	followUp      string
	commands      []pi.Command
	picker        string
	models        []modelInfo
	levels        []string
	compl         completion
	filesCache    []string
	filesFor      string
	filesAt       time.Time
	agentDir      string
	sessions      []pi.Summary
	allSessions   []pi.Summary
	forks         []forkItem
	treeRows      []treeRow
	treeTarget    treeRow
	qSteer        []string
	qFollow       []string
	exportPath    string
	store         *images.Store
	clipboard     images.Clipboard
	attached      map[int]images.Image
	nextImg       int
	imgConfirmed  bool
	pendingText   string
	themeName     string
	imageHint     string
	reduced       bool
	foldOn        bool // finished turns fold their tool rows into a summary line
	cursor        config.CursorConfig
	piOpen        map[string]bool  // the Pi settings sections that are open
	skillChecked  bool             // the startup check for skills sharing a name has run
	skillInv      skills.Inventory // the skill folders as that check read them, for the sidebar's Skills totals
	skillInvOK    bool
	profile       string      // the Pi profile creampi runs under, "" for the default
	upd           updateState // which packages have a newer version
	ag            agentsState // the Agents window
	themeNote     string
	bgLight       bool // the terminal said its background is light
	bgKnown       bool // ... or dark: it answered, so the theme's own background is not used to guess
	noColor       bool // the terminal shows no colours (NO_COLOR, or not a terminal)
	themeGen      int
	themeMod      time.Time
	themeSize     int64
	themeSeen     bool
	themeWarned   bool
	omarchyFile   string
	themesDir     string // the user's themes folder, when it is not the one beside the config file (tests)
	configFile    string
	pendingAttach string
	pendingAlt    bool
	modelInput    []string
	gotInput      bool
	compacting    bool
	onNotify      func(title, body string) tea.Cmd
	passthrough   string

	// after schedules a message; tests replace it so they never sleep.
	after func(d time.Duration, f func() tea.Msg) tea.Cmd

	// Region overrides for tests; nil = the real region.
	Details Region
}

// New returns a model without a backend (tests); use SetBackend for the real thing.
func New() *Model {
	m := &Model{editorRows: 1, sidebarShown: true, mouseOn: true, foldOn: true, powerline: true, styles: theme.Build(theme.Charm())}
	m.md = render.NewMarkdown(theme.Charm())
	m.hl = render.NewHighlighter(theme.Charm())
	m.clock = chat.NewClock(&m.styles)
	m.openTools = map[string]*chat.ToolRow{}
	m.copier, m.setClip = clip.System(), tea.SetClipboard
	m.extErr = map[string]string{}
	m.extWarned = map[string]bool{}
	m.statuses = map[string]string{}
	m.widgets = map[string]widget{}
	m.sideSel = -1
	m.notifyOn = true
	m.matcher = pi.NewMatcher()
	m.matcher.Enable("pi-subagents") // the fleet panel replaces its widget
	m.now = time.Now
	m.ds.fn = realDiffStats
	m.ds.filesFn = realDiffFiles
	m.themeName = "charm"
	m.th = newThumbs()
	m.lens = lens.New()
	m.extAnswered = map[string]bool{}
	m.store, m.clipboard = images.DefaultStore(), images.SystemClipboard()
	m.list = chat.NewList(&m.styles)
	m.ed = editor.New(&m.styles)
	m.after = func(d time.Duration, f func() tea.Msg) tea.Cmd {
		return tea.Tick(d, func(time.Time) tea.Msg { return f() })
	}
	return m
}

// SetBackend connects the model to Pi. send is Program.Send.
func (m *Model) SetBackend(b Backend, send func(tea.Msg)) { m.be, m.send = b, send }

// SetCwd sets the working folder shown in the header and sidebar.
func (m *Model) SetCwd(cwd string) {
	m.cwd = cwd
	m.clock.Cwd, m.clock.Home = cwd, m.homeDir()
}

// Layout returns the current layout.
func (m *Model) Layout() layout.Layout {
	sr := 0
	if m.toast != "" || m.crash != nil || m.outside != nil || m.compacting || len(m.subStatusBits()) > 0 {
		sr = 1
	}
	return layout.Compute(layout.Input{
		W: m.w, H: m.h, EditorRows: m.ed.Rows(), QueueRows: m.queueRows, StatusRows: sr,
		AboveRows: m.osBlockRows() + m.subBlockRows() + m.stripRowsNow() + len(m.widgetLines("aboveEditor")), BelowRows: len(m.widgetLines("belowEditor")),
		SidebarShown: m.sidebarShown, DetailsOpen: m.detailsOpen, Landing: m.showLanding(),
	})
}

// Resize sets the screen size (also used by tests).
func (m *Model) Resize(w, h int) { m.w, m.h = w, h }

// SetWorking tells the help bar whether Pi is running a turn.
func (m *Model) SetWorking(w bool) { m.working = w }

func (m *Model) Init() tea.Cmd {
	var first []tea.Cmd
	if m.themeNote != "" {
		first = append(first, m.showToastKind(m.themeNote, "warning"))
		m.themeNote, m.themeWarned = "", true
	}
	first = append(first, m.watchTheme(), m.loadLanding(), tea.RequestBackgroundColor)
	if m.be == nil {
		return tea.Batch(first...)
	}
	return tea.Batch(append(first, m.initPi())...)
}

// initPi reads the session and everything the screen shows about it, once Pi is there.
func (m *Model) initPi() tea.Cmd {
	m.rebuilding = true
	return tea.Batch(m.loadHistory(), m.loadFacts(), m.lookupBranch(), m.startWatch(), m.osKick(), m.diffKick(), m.autoUpdateCheck(), m.readHealthFile())
}

func (m *Model) nextID(p string) string { m.seq++; return fmt.Sprintf("%s%d", p, m.seq) }

// ---- commands (all IO runs off the UI goroutine) ----

func (m *Model) call(what string, cmd map[string]any) tea.Cmd {
	be := m.be
	return func() tea.Msg {
		if _, err := be.Call(context.Background(), cmd); err != nil {
			return errMsg{what, err}
		}
		return nil
	}
}

func (m *Model) loadHistory() tea.Cmd {
	be := m.be
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "get_messages"})
		if err != nil {
			return errMsg{"load history", err}
		}
		var d struct {
			Messages []json.RawMessage `json:"messages"`
		}
		if json.Unmarshal(r.Data, &d) != nil {
			return errMsg{"load history", fmt.Errorf("bad get_messages data")}
		}
		return historyMsg{d.Messages}
	}
}

func (m *Model) loadState() tea.Cmd {
	be := m.be
	return func() tea.Msg {
		r, err := be.Call(context.Background(), map[string]any{"type": "get_state"})
		if err != nil {
			return errMsg{"load state", err}
		}
		var d struct {
			Model struct {
				ID       string `json:"id"`
				Provider string `json:"provider"`
			} `json:"model"`
		}
		_ = json.Unmarshal(r.Data, &d)
		return stateMsg{model: strings.TrimPrefix(d.Model.Provider+"/"+d.Model.ID, "/")}
	}
}

// ---- outside-write detector ----

const watchEvery = 2 * time.Second

// startWatch (re)creates the detector on the open session file. It supersedes
// any earlier one: results carry a generation number.
func (m *Model) startWatch() tea.Cmd {
	m.watchGen++
	m.watch = nil
	gen, be := m.watchGen, m.be
	return func() tea.Msg {
		file := be.SessionFile()
		if file == "" {
			return watchReady{gen: gen, err: errors.New("no session file")}
		}
		w := sessionwatch.New(file, func(ctx context.Context, since string) ([]string, error) {
			cmd := map[string]any{"type": "get_entries"}
			if since != "" {
				cmd["since"] = since
			}
			r, err := be.Call(ctx, cmd)
			if err != nil {
				return nil, err
			}
			var d struct {
				Entries []struct {
					ID string `json:"id"`
				} `json:"entries"`
			}
			if err := json.Unmarshal(r.Data, &d); err != nil {
				return nil, err
			}
			ids := make([]string, len(d.Entries))
			for i, e := range d.Entries {
				ids[i] = e.ID
			}
			return ids, nil
		})
		return watchReady{gen: gen, w: w, err: w.Baseline()}
	}
}

func (m *Model) scheduleWatch() tea.Cmd {
	gen := m.watchGen
	return m.after(watchEvery, func() tea.Msg { return watchTick{gen} })
}

func (m *Model) pollWatch() tea.Cmd {
	gen, w := m.watchGen, m.watch
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		f, err := w.Poll(ctx)
		return watchResult{gen: gen, foreign: f, err: err}
	}
}

// switchSession runs a session-changing backend call off the UI goroutine.
func (m *Model) switchSession(what string, f func(Backend, context.Context) error) tea.Cmd {
	be := m.be
	return func() tea.Msg { return switchedMsg{what, f(be, context.Background())} }
}

func (m *Model) showToast(s string) tea.Cmd { return m.showToastKind(s, "info") }

func (m *Model) showToastKind(s, kind string) tea.Cmd {
	s = m.scrub(s)
	m.toastID++
	m.toast, m.toastKind = s, kind
	id := m.toastID
	return m.after(5*time.Second, func() tea.Msg { return toastExpire{id} })
}

// ---- update ----

// frameMsg is one tick of the animation clock; stale generations are dropped.
type frameMsg struct{ gen int }

const frameEvery = 50 * time.Millisecond

// Update handles a message, then arms the animation clock if something in view
// needs it. The clock is never armed for an idle chat.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	t0 := time.Now()
	if f, ok := msg.(frameMsg); ok {
		if f.gen != m.clockGen {
			return m, nil
		}
		m.clockArmed = false
		m.frames++
		m.clock.Tick()
		m.edgeScroll()
		return m, m.armClock()
	}
	if _, ok := msg.(progressTickMsg); ok {
		m.progArmed = false // the redraw this message causes writes the keep-alive
		return m, m.armProgress()
	}
	var cmd tea.Cmd
	if m.boot.on {
		cmd = m.bootUpdate(msg)
	} else {
		_, cmd = m.update(msg)
		cmd = tea.Batch(cmd, m.bootSubmit(msg))
	}
	m.timed(msg, time.Since(t0))
	later := m.later
	m.later = nil
	return m, tea.Batch(append([]tea.Cmd{cmd, m.armClock(), m.syncThumbs(), m.armProgress()}, later...)...)
}

// keySeen records when a key arrived so the next handling can report how long it waited.
func (m *Model) keySeen(msg tea.KeyPressMsg) {
	if m.Trace == nil {
		return
	}
	m.keyAt = time.Now()
}

func (m *Model) armClock() tea.Cmd {
	if m.clockArmed || (!m.busy() && !m.boot.on && (m.reduced || !m.list.Animating()) && !m.edgeScrolling() && !m.subAnimating()) {
		return nil
	}
	m.clockArmed = true
	m.clockGen++
	gen := m.clockGen
	every := frameEvery
	if m.reduced { // nothing animates: a once-a-second tick only moves the elapsed time
		every = time.Second
	}
	return m.after(every, func() tea.Msg { return frameMsg{gen} })
}

// busy is true for as long as a turn runs, whatever the chat shows.
func (m *Model) busy() bool { return m.working && m.crash == nil }

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg: // the terminal's own background, which the logo is drawn on
		m.bgLight, m.bgKnown = !msg.IsDark(), true
		return m, nil
	case tea.ColorProfileMsg:
		m.noColor = msg.Profile <= colorprofile.Ascii
		return m, nil
	case tea.WindowSizeMsg:
		m.Resize(msg.Width, msg.Height)
	case tea.KeyboardEnhancementsMsg:
		m.kbdEnh = msg.SupportsKeyDisambiguation()
		m.ed.KbdEnhanced = m.kbdEnh
	case tea.KeyPressMsg:
		m.keySeen(msg)
		if m.quitting {
			return m, nil
		}
		return m.key(msg)
	case tea.PasteMsg:
		if m.sec.sf != nil {
			return m, m.secretPaste(msg.Content)
		}
		if m.lg != nil {
			m.loginPaste(msg.Content)
			return m, nil
		}
		if m.sh.view != nil {
			m.sh.view.Paste(msg.Content)
			return m, nil
		}
		if m.btw != nil {
			m.btwPaste(msg.Content)
			return m, nil
		}
		if m.dv != nil { // the diff viewer owns the keyboard: a paste goes to its input line or nowhere
			m.dvPaste(msg.Content)
			return m, nil
		}
		if m.focus == keys.Editor && !m.helpFull && !m.quitting && m.dialogs.Len() == 0 {
			if path, ok := images.IsImagePath(msg.Content); ok {
				return m, m.attachFile(path)
			}
			return m.editorUpdate(msg)
		}
	case secretSavedMsg:
		return m, m.secretSaved(msg)
	case secretsWatchMsg:
		return m, m.secretsWatched(msg)
	case secretsReloadedMsg:
		return m, m.secretsReloaded(msg)
	case secretAskMsg:
		return m, m.secretAsked(msg.req)
	case secretEndMsg:
		return m, m.secretEnded(msg.req)
	case secretPollMsg:
		return m, m.secretPolled()
	case PiEvent:
		msg.Rec.Raw = m.scrubBytes(msg.Rec.Raw) // the streamed partial output of a tool carries the value
		return m, tea.Batch(m.piEvent(msg.Rec), m.snapEvent(msg.Rec), m.osEvent(msg.Rec), m.diffEvent(msg.Rec.Type, toolNameOf(msg.Rec.Raw)))
	case authProvsMsg:
		return m, m.loginProviders(msg)
	case authStartMsg:
		return m, m.loginStarted(msg)
	case authSentMsg:
		return m, m.loginSent(msg)
	case authLogoutMsg:
		return m, m.loginLoggedOut(msg)
	case loginModelsMsg:
		return m, m.loginModels(msg)
	case urlOpenedMsg:
		return m, nil
	case usageMsg:
		return m, m.usageDone(msg)
	case usageTickMsg:
		return m, m.usageTick(msg)
	case dvRootMsg:
		m.dvRoot(msg)
		return m, nil
	case dvFilesMsg:
		return m, m.dvFiles(msg)
	case dvPatchMsg:
		return m, m.dvPatchDone(msg)
	case titleMsg:
		return m, m.titleArrived(msg)
	case titleSetMsg:
		return m, m.titleSet(msg)
	case piVersionMsg:
		return m, m.piVersionDone(msg)
	case updateTickMsg:
		return m, m.autoUpdateCheck()
	case diffTickMsg:
		return m, m.diffTick(msg)
	case diffStatsMsg:
		return m, m.diffDone(msg)
	case osTickMsg:
		return m, m.osTick(msg)
	case osDoneMsg:
		return m, m.osDone(msg)
	case osGroupsMsg:
		return m, m.osGroups(msg)
	case shellChangesMsg:
		return m, m.shellChanged(msg)
	case sessHitMsg:
		return m, m.sessHit(msg)
	case sessDeletedMsg:
		return m, m.sessDeleted(msg)
	case sessRenamedMsg:
		return m, m.sessRenamed(msg)
	case annotateLoadedMsg:
		return m, m.annotateLoaded(msg)
	case annotateDoneMsg:
		return m, m.annotateDone(msg)
	case appliedMsg:
		return m, m.applied(msg)
	case liveSetMsg:
		return m, m.liveSet(msg)
	case memInjectedMsg:
		return m, m.memoryInjected(msg)
	case memSearchMsg:
		return m, m.memorySearched(msg)
	case btwStartedMsg:
		return m, m.btwStarted(msg)
	case btwUpdateMsg:
		return m, m.btwUpdate(msg)
	case ShellEventMsg:
		return m, m.shellEvent()
	case shellTickMsg:
		return m, m.shellTick()
	case shellTakeoverDoneMsg:
		return m, m.takeoverDone(msg)
	case shellFrameMsg:
		return m, m.shellFrame(msg)
	case ShellOpenMsg:
		return m, m.shellOffered(msg)
	case mcpInvMsg:
		return m, m.mcpInventory(msg)
	case pkgLineMsg:
		return m, m.pkgLine(msg)
	case pkgDoneMsg:
		return m, m.pkgDone(msg)
	case skillsLoadedMsg:
		return m, m.skillsLoaded(msg)
	case loginDoneMsg:
		return m, m.loginDone(msg)
	case modelsLoadedMsg:
		return m, m.modelsLoaded(msg)
	case editorDoneMsg:
		return m, m.editorDone(msg)
	case ctxLoadMsg:
		return m, m.contextLoaded(msg)
	case fleetLoadMsg:
		return m, m.fleetLoaded(msg)
	case fleetTickMsg:
		return m, m.fleetTick(msg)
	case promptHistMsg:
		m.promptHistLoaded(msg)
		return m, nil
	case subLoadMsg:
		return m, m.subLoaded(msg)
	case subTickMsg:
		return m, m.subTick()
	case fleetActMsg:
		return m, m.fleetActed(msg)
	case lensDoneMsg:
		return m, m.lensDone(msg)
	case lensFinishMsg:
		return m, m.lensFinish(msg)
	case overridesSentMsg:
		return m, m.overridesSent(msg)
	case BridgeEvent:
		if msg.Topic == "hello" {
			return m, m.helloEvent(msg)
		}
		if strings.HasPrefix(msg.Topic, "auth.") {
			return m, m.authEvent(msg)
		}
		m.lensEvent(msg)
	case wtInfosMsg:
		return m, m.wtInfos(msg)
	case wtCreatedMsg:
		return m, m.wtCreated(msg)
	case wtRemovedMsg:
		return m, m.wtRemoved(msg)
	case wtMovedMsg:
		return m, m.wtMoved(msg)
	case agentsLoadedMsg:
		return m, m.agentsLoaded(msg)
	case updatesMsg:
		return m, m.updatesLoaded(msg)
	case NoticeMsg:
		return m, m.announceOnce(msg.Level, msg.Text)
	case skillsScanMsg:
		m.skillInv, m.skillInvOK = msg.inv, true
		return m, tea.Batch(func() tea.Msg { return noticesMsg(msg.notes) }, m.runHealth())
	case noticesMsg:
		var cmds []tea.Cmd
		for _, n := range msg {
			cmds = append(cmds, m.announceOnce(n.Level, n.Text))
		}
		return m, tea.Batch(cmds...)
	case CrashMsg:
		c := CrashInfo(msg)
		c.Stderr = m.scrubLines(c.Stderr)
		m.crash, m.working = &c, false
		m.settle()
		txt := "Pi exited unexpectedly"
		if c.Err != nil {
			txt += ": " + c.Err.Error()
		}
		if tail := c.Stderr; len(tail) > 0 {
			if len(tail) > crashLines {
				tail = tail[len(tail)-crashLines:] // the whole tail is in the debug log
			}
			txt += "\n" + strings.Join(tail, "\n")
		}
		m.list.Append(chat.NewNotice(m.nextID("e"), "error", txt, true))
		return m, m.desktop("creampi: Pi exited", txt)
	case historyMsg:
		for i := range msg.msgs {
			msg.msgs[i] = m.scrubBytes(msg.msgs[i]) // a user's !command output is kept in the session file
		}
		m.histRaw = msg.msgs
		return m, m.openHistory(msg.msgs)
	case factsMsg:
		return m.applyFacts(msg)
	case statsMsg:
		m.applyStats(msg)
	case branchMsg:
		if msg.cwd == m.cwd {
			m.branch, m.wtList = msg.branch, msg.wts
			return m, m.diffKick() // a new folder, or the first look: the counts follow the branch
		}
	case tea.FocusMsg:
		m.focusKnown, m.focused = true, true
		return m, m.diffKick()
	case tea.BlurMsg:
		m.focusKnown, m.focused = true, false
	case dialogTick:
		return m, m.onDialogTick(msg.id)
	case themeStatMsg:
		return m, m.onThemeStat(msg)
	case themeTick:
		if msg.gen == m.themeGen {
			return m, m.themePoll(msg.gen)
		}
	case attachedMsg:
		return m, m.onAttached(msg)
	case exportedMsg:
		if msg.err != nil {
			return m, m.showToastKind("export: "+msg.err.Error(), "error")
		}
		m.openExported(msg.path)
	case infoMsg:
		if msg.err != "" {
			return m, m.showToast("info: " + msg.err)
		}
		m.openInfo(msg.rows)
	case lastReplyMsg:
		return m, m.onLastReply(msg)
	case abortedMsg:
		return m, m.onAborted(msg)
	case treeMsg:
		if msg.err != "" {
			return m, m.showToast("tree: " + msg.err)
		}
		m.openTree(msg.rows)
	case forksMsg:
		if msg.err != "" {
			return m, m.showToast("fork: " + msg.err)
		}
		m.openForks(msg.items)
	case importDoneMsg:
		return m, m.importDone(msg)
	case sessionActMsg:
		if msg.what == "fork a copy" { // Pi was restarted, successfully or back on the old session
			m.crash, m.working, m.saving = nil, false, false
		}
		if msg.name != "" && msg.err == nil {
			m.sessionName = msg.name
		}
		return m, m.afterSessionChange(msg.what, msg.err, msg.editor)
	case sessionsMsg:
		if msg.err != "" {
			return m, m.showToast(msg.err)
		}
		m.sessScan = msg.scan
		open := m.openSessions(msg.here, msg.all)
		if msg.scan != nil {
			return m, tea.Batch(open, m.readMore(msg.scan))
		}
		return m, open
	case tea.MouseMsg:
		return m, m.onMouse(msg)
	case inspLoadedMsg:
		return m, m.inspLoaded(msg)
	case inspTickMsg:
		return m, m.inspTick(msg)
	case inspSentMsg:
		return m, m.inspSent(msg)
	case landingMsg:
		m.landMCP = msg.mcp
	case sessLastMsg:
		m.onSessLast(msg)
	case sessBatchMsg:
		return m, m.onSessBatch(msg)
	case modelsMsg:
		if msg.err != "" {
			return m, m.showToast("models: " + msg.err)
		}
		m.openModelPicker(msg.models, "")
	case levelsMsg:
		if msg.err != "" {
			return m, m.showToast("thinking: " + msg.err)
		}
		m.openThinking(msg.levels)
	case filesMsg:
		if msg.cwd == m.cwd {
			m.filesCache, m.filesFor, m.filesAt = msg.files, msg.cwd, m.now()
			m.syncCompl()
		}
	case modelSetMsg:
		m.model = msg.provider + "/" + msg.id
		m.modelRef = msg.provider + "/" + msg.id
		m.modelName = msg.id
		m.provider = msg.provider
		return m, m.loadFacts()
	case histBatchMsg:
		return m, m.onBatch(msg, m.histRaw)
	case stateMsg:
		m.model = msg.model
	case openPathMsg:
		return m, m.openPathDone(msg)
	case openWatchMsg:
		return m, m.openWatched(msg)
	case linkOpenedMsg:
		return m, m.showToast(msg.text)
	case fileEditorDoneMsg:
		if msg.err != nil {
			return m, m.showToast("editor: " + msg.err.Error())
		}
		return m, nil
	case errMsg:
		m.rebuilding = false // never leave events muted if history could not load
		m.replayBuffered(nil)
		return m, m.showToast(msg.what + ": " + msg.err.Error())
	case bashDoneMsg:
		m.bashActive = false
		if msg.err != nil {
			return m, m.showToast("bash: " + msg.err.Error())
		}
		m.list.Append(chat.NewBash(m.nextID("b"), m.scrub(msg.cmd), m.scrub(msg.res.Output), msg.res.ExitCode, msg.res.Cancelled, msg.exclude))
	case healthFileMsg:
		var cmds []tea.Cmd
		for _, n := range msg.notices {
			cmds = append(cmds, m.announce(n.Level, n.Text))
		}
		return m, tea.Batch(cmds...)
	case healthMsg:
		return m, m.healthDone(msg)
	case groupPlanMsg:
		return m, m.groupPlanned(msg)
	case piPausedMsg:
		return m, m.piPaused()
	case piResumedMsg:
		return m, m.piResumed(msg)
	case restartedMsg:
		if msg.err != nil {
			return m, m.showToast("restart failed: " + msg.err.Error())
		}
		m.crash, m.working = nil, false
		m.rebuilding = true
		m.modelErr, m.extWarned = nil, map[string]bool{}
		return m, tea.Batch(m.loadHistory(), m.loadFacts())
	case watchReady:
		if msg.gen != m.watchGen || msg.err != nil {
			return m, nil
		}
		m.watch = msg.w
		return m, m.scheduleWatch()
	case watchTick:
		if msg.gen != m.watchGen || m.watch == nil {
			return m, nil
		}
		return m, m.pollWatch()
	case watchResult:
		if msg.gen != m.watchGen {
			return m, nil
		}
		if len(msg.foreign) > 0 {
			m.outside = msg.foreign // stop polling; the user decides
			return m, nil
		}
		return m, m.scheduleWatch()
	case switchedMsg:
		if msg.err != nil {
			return m, m.showToast(msg.what + ": " + msg.err.Error())
		}
		m.resetLens()
		m.outside, m.resetList, m.working = nil, true, false
		m.rebuilding = true
		m.blocks = nil
		m.modelErr, m.extWarned = nil, map[string]bool{}
		return m, tea.Batch(m.loadHistory(), m.loadFacts(), m.startWatch(), m.osKick())
	case savingMsg:
		m.saving = true
	case copiedMsg:
		said := "copied"
		if msg.lines > 0 {
			said = fmt.Sprintf("copied %d line", msg.lines)
			if msg.lines != 1 {
				said += "s"
			}
		}
		// A local tool (wl-copy, xclip) only reaches the machine creampi runs on. Over
		// SSH or Tailscale that is the wrong clipboard, and the tool still "succeeds"
		// because the tmux server inherited a desktop WAYLAND_DISPLAY. So send the
		// terminal escape as well; the terminal you look at sets its own clipboard.
		// Only a Mac's pbcopy is left alone: it is already where the user is.
		if msg.how == clip.OSC52 {
			return m, tea.Batch(m.setClip(msg.text), m.showToast(said+" (terminal clipboard)"))
		}
		if msg.how == clip.Pbcopy {
			return m, m.showToast(said)
		}
		return m, tea.Batch(m.setClip(msg.text), m.showToast(said))
	case toastExpire:
		if msg.id == m.toastID {
			m.toast = ""
		}
	case quitArmExpire:
		m.quitArmed = false
	}
	return m, nil
}

func (m *Model) piEvent(rec rpc.Record) tea.Cmd {
	cmd := m.piEventInner(rec)
	m.syncWorking()
	return cmd
}

// syncWorking keeps the working row at the end of the chat while a turn runs
// and nothing is streaming, and removes it otherwise.
func (m *Model) syncWorking() {
	items := m.list.Items()
	var last chat.Item
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].ID() != chat.WorkingID {
			last = items[i]
			break
		}
	}
	want := m.working && m.be != nil && !m.rebuilding && (last == nil || !chat.Streaming(last))
	if n := len(items); n > 0 && items[n-1].ID() == chat.WorkingID {
		if want {
			return
		}
		m.list.Remove(chat.WorkingID)
		return
	}
	if _, has := m.list.Get(chat.WorkingID); has {
		m.list.Remove(chat.WorkingID)
	}
	if want {
		m.list.Append(chat.NewWorking(m.clock, m.runStart))
	}
}

func (m *Model) piEventInner(rec rpc.Record) tea.Cmd {
	if m.streamEvent(rec.Type, rec.Raw) {
		if m.statsDue { // an assistant reply ended: its usage moved the context, so ask now, not when the run settles
			m.statsDue = false
			return m.loadStats()
		}
		if s := m.titleWork; s != "" { // a compaction just ended: its summary renames the session
			m.titleWork = ""
			return m.titleCompaction(s)
		}
		return nil
	}
	switch rec.Type {
	case "agent_start":
		m.working = true
		m.turnSeen = true // notices from here on are not the start-up ones
		m.runStart = m.now()
		m.rate.beginRun(m.now())
	case "agent_settled":
		var e struct {
			Aborted bool `json:"aborted"`
		}
		_ = json.Unmarshal(rec.Raw, &e)
		m.working = false
		m.settle()
		m.rate.endRun(m.now())
		m.foldTurns()
		cmd := tea.Batch(m.loadFacts(), m.movePending(), m.applyWhenIdle(), m.runHealth())
		category := m.settleModelErr(e.Aborted)
		if !e.Aborted {
			name := m.sessionName
			if name == "" {
				name = "session"
			}
			if category != "" {
				cmd = tea.Batch(cmd, m.desktop("creampi: stopped on an error", category+" · "+name))
			} else {
				cmd = tea.Batch(cmd, m.desktop("creampi: done", name))
			}
		}
		return cmd
	case "queue_update":
		m.noteQueue(rec.Raw)
	case "extension_ui_request":
		return m.extensionUI(rec.Raw)
	case "extension_error":
		var e struct {
			Path string `json:"extensionPath"`
			Err  string `json:"error"`
		}
		if json.Unmarshal(rec.Raw, &e) == nil && e.Path != "" {
			m.extErr[e.Path] = e.Err
			m.extErr[filepath.Base(e.Path)] = e.Err
			return m.extErrorNotice(rec.Raw)
		}
	case "auto_retry_start":
		m.modelErr = nil // a retry is coming; if it fails too, its message holds the error again
	case "auto_retry_end":
		var e struct {
			Success    bool   `json:"success"`
			FinalError string `json:"finalError"`
		}
		if json.Unmarshal(rec.Raw, &e) == nil && !e.Success && e.FinalError != "" {
			prov := ""
			if m.modelErr != nil {
				prov = m.modelErr.provider
			}
			m.modelErr = &modelErr{provider: prov, text: e.FinalError}
		}
	case "session_info_changed":
		var e struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(rec.Raw, &e)
		m.sessionName = e.Name
	case "thinking_level_changed":
		var e struct {
			Level string `json:"level"`
		}
		_ = json.Unmarshal(rec.Raw, &e)
		m.thinking = e.Level
	}
	return nil
}

// extensionUI answers dialog requests with a cancellation until task 7.2
// builds real dialogs, and shows notifications as toasts.
func (m *Model) extensionUI(raw json.RawMessage) tea.Cmd {
	var r struct {
		ID        string    `json:"id"`
		Method    string    `json:"method"`
		Title     string    `json:"title"`
		Message   string    `json:"message"`
		Text      string    `json:"text"`
		Kind      string    `json:"notifyType"`
		StatusKey string    `json:"statusKey"`
		Status    *string   `json:"statusText"`
		WidgetKey string    `json:"widgetKey"`
		Lines     *[]string `json:"widgetLines"`
		Place     string    `json:"widgetPlacement"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	switch r.Method {
	case "select", "confirm", "input", "editor":
		return m.enqueueExt(raw)
	case "notify":
		if m.lensNotify(r.Message) { // a lens command is running: its output goes to the report
			return nil
		}
		m.noteStartup(r.Kind, r.Message)
		return m.announce(r.Kind, r.Message)
	case "set_editor_text":
		m.ed.SetValue(r.Text)
	case "setStatus":
		m.setStatus(r.StatusKey, r.Status)
	case "setWidget":
		m.setWidget(r.WidgetKey, r.Place, r.Lines)
		if cmd := m.subNotify(); cmd != nil {
			return cmd
		}
	case "setTitle":
		m.windowTitle = r.Title
	}
	return nil
}

func (m *Model) setStatus(key string, text *string) {
	if key == "" || (m.matcher != nil && m.matcher.HideStatus(key)) {
		return
	}
	if text == nil {
		delete(m.statuses, key)
		m.statusKeys = dropKey(m.statusKeys, key)
		return
	}
	if _, ok := m.statuses[key]; !ok {
		m.statusKeys = append(m.statusKeys, key)
	}
	m.statuses[key] = *text
}

func (m *Model) setWidget(key, place string, lines *[]string) {
	if key == subagents.WidgetKey { // data for the fleet panel; never drawn as a widget
		m.subWidget(lines)
	}
	if key == "" || (m.matcher != nil && m.matcher.HideWidget(key)) {
		return
	}
	if lines == nil {
		delete(m.widgets, key)
		m.widgetKeys = dropKey(m.widgetKeys, key)
		return
	}
	if place == "" {
		place = "aboveEditor"
	}
	if _, ok := m.widgets[key]; !ok {
		m.widgetKeys = append(m.widgetKeys, key)
	}
	m.widgets[key] = widget{place: place, lines: append([]string(nil), (*lines)...)}
}

func dropKey(keys []string, k string) []string {
	out := keys[:0]
	for _, x := range keys {
		if x != k {
			out = append(out, x)
		}
	}
	return out
}

func (m *Model) editorUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	res, cmd := m.ed.Update(msg)
	var cmds []tea.Cmd
	cmds = append(cmds, cmd)
	if res.Notice != "" {
		cmds = append(cmds, m.showToast(res.Notice))
	}
	if res.Submit {
		cmds = append(cmds, m.submit(res.Text, res.Alt))
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) classify(name string) editor.CommandKind { return m.classifyCmd(name) }

func (m *Model) submit(text string, alt bool) tea.Cmd {
	a := editor.Route(text, m.working, alt, m.classify)
	if m.upi.active && a.Kind != editor.None && a.Kind != editor.Local {
		return m.showToast("Pi is being updated: it is started again on this session when that is done")
	}
	if m.outside != nil && a.Kind != editor.None && a.Kind != editor.Local {
		return m.showToast("the session file was changed outside creampi — ctrl+r re-opens it, ctrl+g forks")
	}
	switch a.Kind {
	case editor.None:
		return nil
	case editor.Local:
		if cmd, ok := m.runLocal(a.Name, a.Args); ok {
			return cmd
		}
	case editor.Bash:
		if m.be == nil {
			return nil
		}
		m.ed.Clear()
		m.bashActive = true
		be, cmd, ex := m.be, a.Text, a.Exclude
		return func() tea.Msg {
			resp, err := be.Call(context.Background(), map[string]any{"type": "bash", "command": cmd, "excludeFromContext": ex})
			var res rpc.BashResult
			if err == nil {
				err = json.Unmarshal(resp.Data, &res)
			}
			return bashDoneMsg{cmd: cmd, res: res, exclude: ex, err: err}
		}
	case editor.Prompt, editor.Steer, editor.FollowUp:
		if m.be == nil {
			return nil
		}
		imgs := m.usedImages(text)
		if len(imgs) > 0 && !m.sees() && !m.imgConfirmed {
			m.warnNoImages(text, alt)
			return nil
		}
		m.ed.Clear()
		m.clearAttachments()
		typ := map[editor.Kind]string{editor.Prompt: "prompt", editor.Steer: "steer", editor.FollowUp: "follow_up"}[a.Kind]
		titled := tea.Cmd(nil)
		if a.Kind == editor.Prompt {
			titled = m.titleFirstPrompt(a.Text) // before the message joins the list: it must be the first
		}
		// a prompt the user typed is marked for tracing; a steer or follow-up joins a running turn, and an
		// extension command never becomes one
		typed := a.Kind == editor.Prompt && !m.isExtensionCommand(a.Text)
		c := m.sendTyped(typ, a.Text, imgs, typed)
		if a.Kind != editor.Prompt {
			return tea.Batch(c, m.showToast("queued"))
		}
		return tea.Batch(c, titled)
	}
	return nil
}

// quit leaves creampi. Running shell sessions end with it, so it asks first.
func (m *Model) quit() tea.Cmd {
	if running := m.shellsRunning(); len(running) > 0 {
		m.confirmQuitWithShells(running)
		return nil
	}
	return m.quitNow()
}

// quitNow ends the shell sessions (hang-up, then kill after two seconds) while
// Pi shuts down, then leaves.
func (m *Model) quitNow() tea.Cmd {
	m.quitting = true
	be, send, shells := m.be, m.send, m.sh.mgr
	stop := func() tea.Msg {
		if shells != nil {
			done := make(chan struct{})
			go func() { shells.Shutdown(); close(done) }()
			defer func() { <-done }()
		}
		if be != nil {
			be.Shutdown(func() {
				if send != nil {
					send(savingMsg{})
				}
			})
		}
		return tea.QuitMsg{}
	}
	if clear := m.clearThumbs(); clear != nil {
		return tea.Sequence(clear, stop) // take the pictures off the terminal first
	}
	return stop
}

func (m *Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.list.HasMouseSelection() { // any key clears a text highlight, then is handled normally
		m.list.ClearMouseSelection()
	}
	if !m.keyAt.IsZero() {
		m.keyWaited(time.Since(m.keyAt))
		m.keyAt = time.Time{}
	}
	m.sec.lastKey = time.Now()
	if m.sec.sf != nil { // an open secret field owns every key
		return m, m.secretKey(msg)
	}
	if m.sh.view != nil { // the attach view owns the keyboard: all keys go to the program
		return m, m.shellViewKey(msg)
	}
	if m.btw != nil { // the /btw dialog owns the keyboard
		return m, m.btwKey(msg)
	}
	if m.insp != nil { // so does the subagent inspector
		return m, m.inspKey(msg)
	}
	if m.dv != nil { // and the diff viewer
		return m, m.dvKey(msg)
	}
	if m.pp != nil { // the message pop-up
		return m, m.popupKey(msg)
	}
	if m.us != nil { // and the usage window
		return m, m.usageKey(msg)
	}
	if m.lg != nil { // and the sign-in window
		return m, m.loginKey(msg)
	}
	k := msg.String()
	if m.helpFull { // the overlay owns the keyboard
		if k == "esc" || isOverlayKey(k) || (k == "?" && (m.focus == keys.Chat || m.focus == keys.Sidebar)) {
			m.helpFull = false
		}
		return m, nil
	}
	if k == "alt+s" && m.sec.sq != nil && m.sec.sf == nil && !m.secretBlocked() { // enter the secret the agent asked for
		m.secretOpen()
		return m, nil
	}
	if isOverlayKey(k) && m.sh.view == nil { // ctrl+/ and F1 work over a panel too
		m.helpFull = true
		return m, nil
	}
	if m.dialogs.Len() > 0 {
		if m.inGrace() {
			model, cmd := m.editorUpdate(msg)
			m.dialogs.NoteDraft(m.ed.Value())
			return model, cmd
		}
		return m.dialogKey(k)
	}
	if m.crash != nil && k == "ctrl+r" && m.be != nil {
		be, send := m.be, m.send
		return m, func() tea.Msg {
			err := be.Restart(context.Background(), func() {
				if send != nil {
					send(savingMsg{})
				}
			})
			return restartedMsg{err}
		}
	}
	if m.outside != nil && m.crash == nil && m.be != nil && !m.working {
		switch k {
		case "ctrl+r":
			return m, m.switchSession("re-open", Backend.Reopen)
		case "ctrl+g":
			return m, m.switchSession("fork", Backend.Clone)
		}
	}
	if m.focus == keys.Editor && m.compl.open { // an open list takes its keys before the global ones
		switch k {
		case "esc", "up", "down", "tab", "enter":
			return m.complKey(k)
		}
	}
	switch k {
	case "ctrl+g": // only the outside-change fork above uses this key now; it is not help
		return m, nil
	case "f2":
		return m, m.openSettings(setSession)
	case "ctrl+p":
		m.openPalette()
		return m, nil
	case "ctrl+v":
		if m.focus == keys.Editor {
			return m, m.attachClipboard()
		}
	case "alt+e", "alt+E":
		if m.focus == keys.Editor {
			return m, m.editPromptExternally()
		}
	case "ctrl+l":
		return m, m.loadModels()
	case "ctrl+f":
		if m.focus == keys.Editor || m.focus == keys.Chat {
			return m, m.openFleet()
		}
	case "ctrl+r": // after a crash or an outside change the key restarts or re-opens (above); otherwise it searches
		if m.focus == keys.Editor {
			return m, m.openPromptHist()
		}
	case "ctrl+b":
		return m, m.toggleLayout()
	case "alt+d":
		if m.focus == keys.Editor || m.focus == keys.Chat {
			return m, m.focusDetails()
		}
	case "alt+b", "alt+B":
		if m.focus == keys.Editor || m.focus == keys.Chat {
			return m, m.openBtw("")
		}
	case "ctrl+o":
		if m.focus == keys.Editor || m.focus == keys.Chat {
			return m, m.attachShell("")
		}
	case "alt+shift+p", "alt+P":
		if m.focus == keys.Editor || m.focus == keys.Chat {
			return m, m.askSpawn()
		}
	case "ctrl+s":
		return m, m.loadSessions()
	case "ctrl+t":
		return m, m.loadLevels()
	case "tab":
		if m.focus == keys.Editor {
			m.setFocus(keys.Chat)
		} else {
			m.setFocus(keys.Editor)
		}
		return m, nil
	case "ctrl+d":
		if m.focus == keys.Chat { // half a page there: the chat's own key
			break
		}
		m.ToggleDetails()
		return m, nil
	case "ctrl+c":
		return m.ctrlC()
	case "esc":
		if m.focus == keys.Chat { // the chat undoes its own smallest thing first
			return m.chatEsc()
		}
		switch {
		case m.focus == keys.Sidebar: // back to where the keyboard came from (the details panel closes if focus opened it)
			m.leaveSide()
		case m.detailsOpen:
			m.detailsOpen = false
		case m.focus == keys.Chat:
			m.setFocus(keys.Editor)
		case m.bashActive && m.be != nil:
			return m, m.call("abort bash", map[string]any{"type": "abort_bash"})
		case m.working && m.be != nil:
			return m, m.abortRun()
		}
		return m, nil
	}
	if m.focus == keys.Editor && m.compl.open {
		switch k {
		case "ctrl+n", "ctrl+p":
			return m.complKey(k)
		}
	}
	switch m.focus {
	case keys.Chat:
		return m.chatKey(k)
	case keys.Sidebar:
		return m.sidebarKey(k)
	}
	if k == "/" && m.ed.Value() == "" { // the first character of a prompt: the commands dialog, like Crush
		m.openPalette()
		return m, nil
	}
	model, cmd := m.editorUpdate(msg)
	m.syncCompl()
	return model, tea.Batch(cmd, m.refreshFiles())
}

// ctrlC clears the editor; on an empty editor the second press quits.
func (m *Model) ctrlC() (tea.Model, tea.Cmd) {
	if m.ed.Value() != "" {
		m.ed.Clear()
		return m, nil
	}
	if m.quitArmed {
		return m, m.quit()
	}
	m.quitArmed = true
	return m, tea.Batch(m.showToast("press ctrl+c again to quit"),
		m.after(2*time.Second, func() tea.Msg { return quitArmExpire{} }))
}

// setFocus moves the keyboard. Entering the chat puts its cursor on the text (where it last was
// if that is still on screen) and marks no message. Leaving the chat ends a keyboard selection
// and forgets a half-typed command, so neither lingers; the cursor itself is remembered.
func (m *Model) setFocus(f keys.Focus) {
	if m.focus == keys.Sidebar && f != keys.Sidebar && m.detailsByFocus { // focus opened the panel: leaving closes it
		m.detailsOpen, m.detailsByFocus = false, false
	}
	if f != keys.Chat {
		m.endVisual()
		m.vim.Reset()
	}
	m.focus = f
	m.list.Focused = f == keys.Chat
	if f == keys.Chat {
		m.list.EnterChat()
	}
}

// sidebarKey handles keys while the sidebar (or the details panel) has focus.
func (m *Model) sidebarKey(k string) (tea.Model, tea.Cmd) {
	if k == "ctrl+w" || m.vim.Pending() == "ctrl+w" { // ctrl+w h goes back to the chat, as ctrl+w l came
		if r := m.vim.Key(k); r.Act == vimkeys.FocusLeft {
			m.leaveSide()
		}
		return m, nil
	}
	if m.inPanel() { // the header layout: the details panel, which has only its totals blocks
		return m.panelKey(k)
	}
	switch k {
	case "?":
		m.helpFull = true
	case "h", "alt+d":
		m.leaveSide()
	case "j", "down":
		m.moveSide(1)
	case "k", "up":
		m.moveSide(-1)
	case "x", "T":
		entries := sidebar.Flat(m.sideData())
		if m.sideSel >= 0 && m.sideSel < len(entries) {
			if cmd, ok := m.sidebarShellKey(entries[m.sideSel].Ref, k); ok {
				return m, cmd
			}
		}
	case "enter":
		entries := sidebar.Flat(m.sideData())
		if m.sideSel >= 0 && m.sideSel < len(entries) {
			e := entries[m.sideSel]
			if cmd, ok := m.sidebarShellKey(e.Ref, "enter"); ok {
				return m, cmd
			}
			if cmd, ok := m.openSideRef(e.Ref); ok {
				return m, cmd
			}
			return m, m.showToast(e.Label)
		}
	}
	return m, nil
}

// panelKey handles the keys of the details panel: j and k move the highlight between its blocks, Enter opens
// the highlighted block's full view, and h, Esc and alt+d give the keyboard back.
func (m *Model) panelKey(k string) (tea.Model, tea.Cmd) {
	blocks := m.panelBlocks()
	switch k {
	case "?":
		m.helpFull = true
	case "h", "alt+d":
		m.leaveSide()
	case "j", "down", "l", "right":
		if len(blocks) > 0 {
			m.sideSel = min(m.sideSel+1, len(blocks)-1)
		}
	case "k", "up", "left":
		m.sideSel = max(m.sideSel-1, 0)
	case "enter":
		if m.sideSel >= 0 && m.sideSel < len(blocks) {
			if cmd, ok := m.openSideRef(blocks[m.sideSel].ref); ok {
				m.leaveSideFor()
				return m, cmd
			}
		}
	}
	return m, nil
}

// openSideRef does what Enter does on a sidebar entry or a panel block that stands for ref: the full view of
// a section, a skill's switch, or a diagnostic or file in the prompt. It reports false for a ref it does not know.
func (m *Model) openSideRef(ref string) (tea.Cmd, bool) {
	switch {
	case ref == "view:diff":
		return m.openDiff(), true
	case ref == "view:problems":
		return m.openProblems(), true
	case ref == "view:skills":
		return m.openSettings(setSkills), true
	case ref == "view:health":
		return m.openHealth(), true
	case ref == "view:notifications":
		return m.openNotifications(), true
	case strings.HasPrefix(ref, "skill:"):
		m.set.pick = &setPick{tab: setSkills, name: strings.TrimPrefix(ref, "skill:")}
		return m.openSettings(setSkills), true
	case strings.HasPrefix(ref, "lens:"):
		m.insertLensRef(ref)
		return nil, true
	}
	if p, ok := strings.CutPrefix(ref, "file:"); ok { // @path into the prompt, as for a diagnostic
		m.insertLensRef("lens:" + p + ":0")
		return nil, true
	}
	return nil, false
}

// focusDetails is alt+d: from the prompt or the chat, the keyboard goes to the details: the sidebar, or in the
// header layout the panel, opened if it is closed. The first of its blocks (or entries) is highlighted.
func (m *Model) focusDetails() tea.Cmd {
	if m.focus == keys.Sidebar {
		m.leaveSide()
		return nil
	}
	if m.Layout().Sidebar.Empty() { // the header layout: the details panel is the side
		if m.showLanding() {
			return m.showToast("nothing to show yet: the start screen has it all")
		}
		if !m.detailsOpen {
			m.detailsOpen, m.detailsByFocus = true, true
		}
	}
	m.sideReturn = m.focus
	m.sideSel = 0
	m.setFocus(keys.Sidebar)
	return nil
}

// leaveSide gives the keyboard back to where it was before the details had it: the prompt or the chat.
func (m *Model) leaveSide() {
	back := m.sideReturn
	if back != keys.Editor {
		back = keys.Chat
	}
	m.setFocus(back)
}

// leaveSideFor is leaveSide for an action that opens a window over the screen: the panel closes if focus
// opened it, and the keyboard goes back to where it was.
func (m *Model) leaveSideFor() { m.leaveSide() }

func (m *Model) moveSide(n int) {
	entries := sidebar.Flat(m.sideData())
	if len(entries) == 0 {
		return
	}
	if m.sideSel < 0 {
		m.sideSel = 0
	} else {
		m.sideSel = min(max(m.sideSel+n, 0), len(entries)-1)
	}
	line := sidebar.EntryLine(m.sideData(), 32, m.sideSel, &m.styles)
	h := m.Layout().Sidebar.Dy()
	if h < 1 {
		h = m.Layout().Details.Dy()
	}
	if h < 1 {
		h = 1
	}
	if line < m.sideScroll {
		m.sideScroll = max(line, 0)
	} else if line >= m.sideScroll+h {
		m.sideScroll = line - h + 1
	}
}

// ---- view ----

func (m *Model) View() tea.View {
	t0 := time.Now()
	v := tea.NewView(m.Render())
	v.AltScreen = true
	v.ReportFocus = true
	v.MouseMode = m.mouseMode()
	m.timed("view", time.Since(t0))
	v.ProgressBar = m.progressBar()
	v.WindowTitle = m.windowTitle
	if v.WindowTitle == "" {
		v.WindowTitle = "creampi"
		if m.profile != "" {
			v.WindowTitle += " · " + m.profile
		}
		if m.sessionName != "" {
			v.WindowTitle += " — " + m.sessionName
		}
		if len(m.wtList) > 1 && m.cwd != "" { // several worktrees: say which one
			v.WindowTitle += " · " + filepath.Base(m.cwd)
		}
	}
	l := m.Layout()
	if m.sec.sf != nil && l.Mode != layout.TooSmall && !l.Editor.Empty() {
		v.Cursor = m.secretCursor(l.Editor)
	} else if m.focus == keys.Editor && !m.helpFull && l.Mode != layout.TooSmall && !l.Editor.Empty() {
		if c := m.ed.Cursor(); c != nil {
			v.Cursor = m.promptCursor(l.Editor.Min.X+1+c.Position.X, l.Editor.Min.Y+1+c.Position.Y)
		}
	}
	return v
}

// Render composes the whole screen as one string.
func (m *Model) Render() string {
	if m.working {
		m.ed.SetPlaceholder("Working… enter steers the turn")
	} else {
		m.ed.SetPlaceholder(m.bootPlaceholder())
	}
	if m.busy() || m.boot.on { // the turn's one animation: the prompt's marker, on screen however the chat is scrolled
		m.ed.SetMarker(m.clock.Spinner())
	} else {
		m.ed.SetMarker("")
	}
	l := m.Layout()
	if l.Mode == layout.TooSmall {
		return lipgloss.Place(max(m.w, 1), max(m.h, 1), lipgloss.Center, lipgloss.Center,
			fmt.Sprintf("terminal too small\n%s — need at least %d×%d", sizeText(m.w, m.h), layout.MinCols, layout.MinRows))
	}
	m.list.SetSize(l.Chat.Dx(), l.Chat.Dy())
	m.list.Focused = m.focus == keys.Chat
	m.ed.SetWidth(l.Editor.Dx() - 2)
	var layers []*lipgloss.Layer
	add := func(r image.Rectangle, fn Region, z int) {
		if r.Empty() || fn == nil {
			return
		}
		layers = append(layers, lipgloss.NewLayer(Fit(fn(r), r.Dx(), r.Dy())).X(r.Min.X).Y(r.Min.Y).Z(z))
	}
	add(l.Header, m.headerRegion, 0)
	add(l.Chat, m.chatRegion, 0)
	add(l.Queue, m.queueRegion, 0)
	add(l.Above, m.aboveRegion, 0)
	add(l.Status, m.statusRegion, 0)
	add(l.Editor, m.editorRegion, 0)
	if box := m.complView(l.Editor.Dx()); box != "" && !l.Editor.Empty() {
		_, bh := lipgloss.Size(box)
		y := l.Editor.Min.Y - bh
		if y < 0 {
			y = 0
		}
		layers = append(layers, lipgloss.NewLayer(box).X(l.Editor.Min.X).Y(y).Z(8))
	}
	add(l.Below, m.widgetRegion("belowEditor"), 0)
	add(l.Sidebar, m.sidebarRegion, 0)
	add(l.ModeLine, m.modeLine, 0)
	add(l.Details, m.detailsRegion, 10) // overlays the chat
	if top := m.dialogs.Top(); top != nil {
		box := dialog.RenderBox(top, m.w, m.h, &m.styles)
		bw, bh := lipgloss.Size(box)
		layers = append(layers, lipgloss.NewLayer(box).X(max((m.w-bw)/2, 0)).Y(max((m.h-bh)/2, 0)).Z(15))
	}
	if lay := m.inspLayer(); lay != nil {
		layers = append(layers, lay)
	}
	if lay := m.dvLayer(); lay != nil {
		layers = append(layers, lay)
	}
	if lay := m.popupLayer(); lay != nil {
		layers = append(layers, lay)
	}
	if lay := m.usageLayer(); lay != nil {
		layers = append(layers, lay)
	}
	if lay := m.loginLayer(); lay != nil {
		layers = append(layers, lay)
	}
	if lay := m.btwLayer(); lay != nil {
		layers = append(layers, lay)
	}
	if lay := m.shellViewLayer(); lay != nil {
		layers = append(layers, lay)
	}
	if m.helpFull {
		box := m.keyOverlay(m.w, m.h)
		bw, bh := lipgloss.Size(box)
		layers = append(layers, lipgloss.NewLayer(box).X(max((m.w-bw)/2, 0)).Y(max((m.h-bh)/2, 0)).Z(20))
	}
	return lipgloss.NewCanvas(m.w, m.h).Compose(lipgloss.NewCompositor(layers...)).Render()
}

// headerRegion is the one-row header of the compact layout: the Pi profile this creampi runs,
// then the session's name, and at the right the key for the details panel. The folder, the
// branch, the diff counts and the context use are on the mode line and are not repeated here.
func (m *Model) headerRegion(r image.Rectangle) string {
	st := &m.styles
	profile := m.profile
	if profile == "" {
		profile = "default"
	}
	hint := "open"
	if m.detailsOpen {
		hint = "close"
	}
	right := m.headerRight("ctrl+d " + hint)
	left := logo.OneRow(m.logoLook()) + " " + st.Primary.Bold(true).Render(ansi.Truncate(profile, max(r.Dx()/3, 6), "…")) + " " + theme.Travel("╱", 4, m.motionPhase(), st.T.Primary, st.T.FgFaint) + " "
	title := m.sessionTitle()
	if title == "" {
		title = "new session"
	}
	room := max(r.Dx()-ansi.StringWidth(left)-ansi.StringWidth(right)-2, 4)
	name := st.Subtle.Render(ansi.Truncate(title, room, "…"))
	gap := max(r.Dx()-ansi.StringWidth(left)-ansi.StringWidth(name)-ansi.StringWidth(right), 1)
	return ansi.Truncate(left+name+strings.Repeat(" ", gap)+right, max(r.Dx(), 1), "…")
}

// sessionTitle is what names the session: its name when it has one, else the first prompt.
func (m *Model) sessionTitle() string {
	title := strings.TrimSpace(m.sessionName)
	if title == "" && len(m.ed.History()) > 0 {
		title = strings.TrimSpace(m.ed.History()[0])
	}
	return strings.Join(strings.Fields(title), " ")
}

func (m *Model) chatRegion(r image.Rectangle) string {
	if m.showLanding() {
		return m.landingView(r)
	}
	out := m.list.View()
	if m.list.NewBelow() {
		lines := strings.Split(out, "\n")
		lines[len(lines)-1] = m.styles.Info.Render("↓ new content below — G")
		out = strings.Join(lines, "\n")
	}
	return out
}

func (m *Model) statusRegion(r image.Rectangle) string {
	switch {
	case m.crash != nil:
		return m.styles.Err.Render("Pi exited") + m.styles.Muted.Render(" — ctrl+r restarts it on this session")
	case m.outside != nil:
		return m.styles.Err.Render("session changed outside creampi") +
			m.styles.Muted.Render(" — sending is blocked · ctrl+r re-open · ctrl+g fork")
	}
	var parts []string
	if m.compacting {
		parts = append(parts, m.styles.Info.Render("compacting…"))
	}
	if m.toast != "" {
		parts = append(parts, m.toastStyle().Render(m.toast))
	}
	if bits := m.subStatusBits(); len(bits) > 0 {
		parts = append(parts, strings.Join(bits, m.styles.Muted.Render(" · ")))
	}
	return ansi.Truncate(strings.Join(parts, "  "), max(r.Dx(), 1), "…")
}

func (m *Model) toastStyle() lipgloss.Style {
	switch m.toastKind {
	case "error":
		return m.styles.Err
	case "warning":
		return m.styles.Warn
	default:
		return m.styles.Info
	}
}

func (m *Model) sidebarRegion(r image.Rectangle) string {
	return sidebar.Render(m.sideData(), r.Dx(), r.Dy(), &m.styles)
}

// aboveRegion is the OpenSpec block, then the draft attachments strip, with extension widgets
// under them.
func (m *Model) aboveRegion(r image.Rectangle) string {
	lines, _ := m.osBlock(r.Dx())
	lines = append(lines, m.subBlock(r.Dx())...)
	lines = append(lines, m.stripLines()...)
	lines = append(lines, strings.Split(m.widgetRegion("aboveEditor")(r), "\n")...)
	return strings.Join(lines, "\n")
}

func (m *Model) widgetRegion(place string) Region {
	return func(r image.Rectangle) string {
		var out []string
		for _, ln := range m.widgetLines(place) {
			out = append(out, m.styles.Subtle.Render(ansi.Truncate(ln, max(r.Dx(), 1), "…")))
		}
		return strings.Join(out, "\n")
	}
}

// Fit crops or pads s to exactly w columns by h rows (ANSI-aware).
func Fit(s string, w, h int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > h {
		lines = lines[:h]
	}
	for i, ln := range lines {
		if ansi.StringWidth(ln) > w {
			ln = ansi.Truncate(ln, w, "")
		}
		if pad := w - ansi.StringWidth(ln); pad > 0 {
			ln += strings.Repeat(" ", pad)
		}
		lines[i] = ln
	}
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", w))
	}
	return strings.Join(lines, "\n")
}

func sizeText(w, h int) string { return fmt.Sprintf("%d×%d", w, h) }

// timed records how long one UI-loop step took, when timing is on. msg is the
// message type name, or "view" for a draw.
func (m *Model) timed(msg any, d time.Duration) {
	if m.Trace == nil {
		return
	}
	name := "view"
	if msg != "view" {
		name = fmt.Sprintf("%T", msg)
	}
	m.Trace.Printf("ui %s %s", name, d)
}

// keyWaited records how long a key waited between arrival and handling.
func (m *Model) keyWaited(d time.Duration) {
	if m.Trace == nil {
		return
	}
	m.Trace.Printf("ui key-wait %s", d)
}
