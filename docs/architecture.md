# Architecture

creampi is a Go program with one job: draw and drive a terminal UI for Pi. It is not an in-process Pi library. Pi
runs as a child process in RPC mode, and everything crosses a process boundary as JSON lines.

```text
              +--------------------------- creampi (one process) ----------------------------+
 terminal <-> |  Bubble Tea model (internal/ui/app)                                           |
              |    ^ app.PiEvent / bridge pushes / crash        | actions via app.Backend     |
              |    |                                            v                             |
              |  rpc.Client (framing, correlation)  <->  proc.Runner (one Pi child's life)    |
              |  bridge.Server (Unix socket)                                                  |
              +----------+--------------------------------------+-----------------------------+
                         | stdin/stdout JSON lines              | Unix socket + token
                         v                                      v
                  pi --mode rpc  <---- loads ---->  creampi-bridge.ts, then the extension set
```

## The pieces

| Package | Job |
|---------|-----|
| `cmd/creampi` | The composition root: resolves the session, takes its lock, starts the bridge, opens the Bubble Tea program, starts Pi behind it (`piprocess.go`, `launch.go`) and forwards process, bridge, shell and crash events into the app |
| `internal/rpc` | Starts Pi and talks to it. Frames stdout JSON, correlates responses to requests, forwards queued events, keeps a bounded tail of stderr and owns shutdown |
| `internal/proc` | The life of one Pi child: tracks the active session and working folder, waits for `get_state` on start, restarts for a new session or fork, reports unexpected exits |
| `internal/bridge` and `extension/` | The Go end of an optional Unix-socket protocol, and `creampi-bridge.ts`, the extension that speaks it. The extension is embedded in the binary, and each build writes and loads its own copy (`pack.Store.Companion`) |
| `internal/ui/app` | The Bubble Tea model and its `Backend` boundary. `RunnerBackend` adapts the runner, locks and bridge; tests use a fake backend |
| `internal/ui/*` | Focused renderers and controls: `chat` (transcript list, tool rows, subagent cards, text selection), `editor`, `dialog`, `sidebar`, `layout`, `keys`, `theme`, `render` (Markdown, highlighting), `diffview` (diff lines, their two layouts and a git patch parser), `kitty` (images), `shellview` |
| `internal/pi` | Pi's sessions, indexes and commands as creampi reads them |
| `internal/lock` | Per-session sidecar locks |
| `internal/agentdir` | Pi's agent folder in use, and the key creampi files its secrets under |
| `internal/pack` | The set of extensions creampi brings and the Pi they run on: the list (`Items`), the lock file with versions and checksums, the download (`Install`), and the arguments and variables Pi is started with (`Launch`) |
| `internal/snapshot` | What a shell command changed: the state of the git repositories a session works in, taken before and after |
| `internal/config`, `internal/settings`, `internal/overrides` | creampi's config, Pi's settings files, and session-only switches |
| `internal/subagents`, `internal/agents` | Reads pi-subagents' run state for the fleet and its agent definitions for the Agents window |
| `internal/openspec`, `internal/lens`, `internal/worktree`, `internal/mcp`, `internal/memfiles`, `internal/packages`, `internal/skills` | The data behind the workflow panels and settings |
| `internal/usage` | Usage readers for each provider with a subscription or key creampi can read, and `PiAuth`, which gets credentials from `pi auth` |
| `internal/openable`, `internal/pane` | What the chat points at (`Find` reads files, links and lines from a text; `Resolver` turns a path into one regular file, refusing the secrets file and the state folder) and the tmux wrapper that opens a pane only with two or more arguments, `#` written `##` in a folder |
| `internal/gitdiff` | Read-only `git` for the diff counts and the diff viewer: default branch, merge base, file lists with line counts, and patches, each call with a timeout |
| `internal/shell`, `internal/shelltool` | Managed shell sessions and the model-facing tool |
| `internal/harness`, `internal/fakepi` | Hermetic test support |
| `internal/doctor`, `internal/install` | `creampi doctor` and `creampi install` |
| `internal/langfuse` | The small client behind the annotate window: settings in the plugin's order and the address rule (https, or http on this machine), Basic auth, a 10-second timeout and no redirect, finding a turn's trace (observations list, the older trace list as a fallback), score configs, saving a score under a hashed id, comments and queues. It only runs when the user asks, and `Settings.Redact` hides its keys from the debug log |
| `internal/guide`, `internal/report` | The `creampi` skill's text, filled from the build (version, commit, issue tracker, `internal/pack`) and written to the data folder, and the block `creampi doctor --report` prints (no process started: the packages import neither `os/exec` nor the network; secrets scrubbed by name, the home folder as `~`) |

## Control flow

The main event path is:

```text
Pi stdout -> rpc.Client.Events() -> runner OnClient callback -> app.PiEvent -> Bubble Tea model
```

Bridge pushes and runner crashes become their own app messages. Actions travel the other way: the model calls a
method on `app.Backend`, which sends a Pi RPC request or a bridge call. The model never blocks on I/O. Anything that
may take time (reading status files, running the OpenSpec CLI, scanning sessions) is a `tea.Cmd` that returns a
message, and a message carrying a generation number is dropped if the window it was for has since closed.

## Rules that keep it working

- **Stdout is Pi's RPC stream.** Nothing in the companion extension may write to it, and creampi never prints on
  Pi's stdout. The extension never uses `console.log`.
- **The bridge is optional.** It is feature-gated by the extension's hello. Callers handle `bridge.ErrNoBridge`
  instead of assuming it exists, so creampi still works when no extension is connected.
- **Secrets stay out of tools.** The extension is loaded only for creampi-launched Pi. `CREAMPI_SOCK` and
  `CREAMPI_TOKEN` are never exposed to tools or subagent children.
- **Session changes go through the runner.** The runner's tracked session and the session lock must stay in step.
  Use `RunnerBackend`'s `Sync`, `follow` and lock-switching paths, never a bare session-changing RPC call. A
  `switch_session` changes the child's working folder.
- **Pi will not resume a session whose folder is gone** (it fails in non-interactive modes; checked against Pi
  1.3). `Runner.Restart` therefore forks the session into `FallbackDir` (the repository for a `.worktrees/` path,
  else the nearest existing ancestor) and announces it, rather than failing. `--fork` works from any existing folder
  and leaves the source file untouched.
- **Extensions re-import on reload.** The extension keeps its socket address and token on `globalThis` for that
  reason.
- **RPC timeouts.** `rpc.Client` applies a 30-second default when the caller gives no deadline, except for `prompt`,
  `compact`, `abort` and `bash`. Pass a context deadline where you need another.
- **Stay responsive.** The UI keeps handling keys while external work waits. Tests drive commands asynchronously where
  an extension request can wait for a dialog.

## How the transcript is drawn

`chat.List` is a lazy list: only items that touch the viewport are rendered, and each rendering is cached by item id,
width, version and expanded state, so scrolling and streaming never re-render the history. An item's `Version`
changes when its content changes; a running tool row also changes it per animation frame.

- **Tool rows** are drawn by a registry that maps a tool name to its renderer, with special renderers for
  `subagent` and the pi-lens tools. A row is `icon name main k=v … duration` plus a capped body.
- **The subagent row** reads pi-subagents' partial results (`AgentProgress`: task, current tool, recent output, tool
  counts, tokens) with defensive parsing, because fields differ between pi-subagents versions. Elapsed time is
  computed at draw time so it keeps counting between updates, and rendered cards are cached per child.
- **The text layer** (`chat/textlayer.go`) says, for each rendered line of an item, where its text is (after the message
  bar, rail or border, before the padding) and whether the line only continues the one before it because the text was
  wrapped (with a space, or in the middle of a word). It is built lazily, for the items the cursor, a selection or the
  scrollbar touch, and cached beside the item's lines; drawing alone never builds it. Items that wrap their own text
  record their wraps while wrapping. A Markdown reply is rendered a second time at a width where nothing wraps, and
  `render.SoftWraps` matches the words of the two renderings to find the wraps (fenced code and tables are never
  joined; when the words do not line up the item falls back to one line per row). Everything that reads text uses it:
  the cursor, the highlight, copying, `yy` and `yip`.
- **The chat cursor** (`chat/cursor.go`) is a cell in content coordinates that only stands on text. Motions work over
  the text layer; `internal/ui/vimkeys` is a pure parser from keys (`g`, `z`, `y`, `ctrl+w` prefixes, `yip`) to
  actions, and `app/chatkeys.go` applies them. The list follows new output only while the cursor is on the last line
  of text, so reading above it is never disturbed.
- **Selection** has two ends in content coordinates, so it survives scrolling, and an origin: a mouse selection is
  cleared by any key, a keyboard (visual) one only by its own commands. The highlight is an overlay added when the
  visible lines are assembled, after the cache, so it never changes the layout, and it covers only the text layer's
  columns. The copied text is built from the same layer.
- **The scrollbar** (`chat/scrollbar.go`) takes the last column of the chat, reserved even when it is not drawn. Item
  heights are exact for items rendered at the current width and estimated from their text for the rest, so the
  history is not rendered to draw it. The mouse handles a press on that column before any text selection starts.

## Diffs

`internal/ui/diffview` holds the diff-line model and the two ways to draw it (one column, or old beside new) and a
parser for `git diff` output (renames, new, deleted and binary files, "\ No newline at end of file"). The edit and
write rows of the chat and the diff viewer share it, so a diff looks the same in both. `diffview.Render` is the one
entry point: it draws unified or side by side, wraps long lines when asked, highlights the words that differ between a
removed line and the added line paired with it (tokens diffed with `go-udiff`), marks search matches and draws notes
under their lines. It reports where the cursor can stand (a `Stop`: a line, or a removed and an added line side by
side, or a wrapped line, each one stop), the row each hunk starts at and which stops hold a match, because in a
side-by-side or wrapped diff rows are not one per line. `Underlay` draws the cursor's background behind a row without
drawing the diff again.

`internal/gitdiff` runs `git` with `GIT_OPTIONAL_LOCKS=0`, a timeout on every call, and `-C`-style paths from the
repository's top level. The counts in the header come from `gitdiff.Stats`; the model (`app/diffstats.go`) schedules
reads off the UI loop, waits a moment so a burst of triggers gives one read, keeps reads two seconds apart, throws
away a result for another folder, and shows nothing after a failure rather than a wrong number. The viewer
(`app/diffviewer.go`) is a state that owns the keyboard and the mouse like the subagent inspector. Each file's patch is
loaded when the file is selected and cached until the viewer closes; the Last turn scope is built from the edit and
write rows by `chat.LastTurnEdits`. Reviewing (`app/diffreview.go`) keeps the search, the files marked reviewed and the
notes in the viewer's memory; closing the viewer turns the notes into a draft in the prompt.

## Signing in and usage limits

**Model calls go through the bridge.** Session titles and `/btw` side questions need a model with Pi's
providers and sign-ins, including those an extension registers. The companion's `model.complete` feature runs
`ctx.modelRegistry.streamSimple()` inside the running Pi and pushes the text so far as `model.delta` events to the one
caller waiting for it (`bridge.Server.Complete`); nothing is added to the session. Side questions get Pi's own read-only
tools (`createReadOnlyTools`), the secrets guard and value hiding. Without the feature creampi starts a separate Pi with no
extension but `extension/side-guard.ts`, which refuses creampi's state folder (the secrets, the log) to its read tools.

**What fills the context** (`/context`, `app/contextview.go`) uses the companion's `context.sizes` feature. At each
`before_agent_start` the companion records the size in characters of every context file (by path), every skill's advertised
entry (name, description and location, with the tags Pi 1.5 wraps them in) and every custom section; at each
`before_provider_request` it records the system prompt as sent and each tool's declaration, for the request formats it can
read (the same ones whose system prompt it can find: otherwise the tools are reported as unknown, never guessed). Handlers
that run after the companion's, and edits other extensions make later in `before_provider_request`, are not counted, which
is what the *Not accounted for* row is for. Only names, paths and counts are kept and sent, cleared when a session starts.
creampi adds the conversation's size by role from `get_messages`, Pi's measured total from `get_session_stats`, and, while
the companion has no request to read, the skills it finds itself. A real-Pi test (`e2e_context_test.go`) checks the
reported sizes against the request body Pi actually sent.

**Sign-in goes through the bridge.** Pi 1.3.0 has no RPC command for it. The companion extension advertises an
`auth.login` feature only when `ctx.modelRegistry.runtime` has `login`, `logout`, `getProviders`, `getProvider` and
`getProviderAuthStatus` (an undocumented internal that may change between Pi versions).
creampi calls `auth.providers`, `auth.login.start {provider, method}`, `auth.login.answer {loginId, promptId, value}`,
`auth.login.cancel` and `auth.logout`, and the extension pushes `auth.event` (a link, a device code, progress, info),
`auth.prompt` (text, secret, pasted code, choice) and `auth.done`. Events are whitelisted field by field, so no credential
can be in one; an answer goes in once and is blotted out of any error text; one sign-in runs at a time; and the extension
writes nothing to stdout or any log. A stored credential makes Pi update its running model list itself, so the window
reloads nothing but checks `get_available_models` to tell the user how many models arrived. Without the feature,
`/login` falls back to `handOverToPi`.

**Usage is read in Go.** `internal/usage` has one `Reader` per provider (Claude, ChatGPT/Codex, OpenRouter, xAI,
OpenCode Go). Each pins its host to its base URL, refuses to send a credential over plain http (the loopback address aside)
or to follow a redirect to another host, times out after 10 seconds, reads the answer into structs whose fields are all
optional, and returns only fixed error messages (`sign-in expired`, `could not read usage`, `timed out`), never response
text. Credentials come from `usage.PiAuth`, which runs `pi auth check --provider <id> --json --credentials` with the
running Pi's binary and environment (minus the bridge's socket and token): one process gives both the readiness and the
secret, and Pi refreshes an expired sign-in under its own `auth.json` lock, which re-reads the credential first, so a
second process cannot clash with the running Pi. `usage.Loader` ties the two together per provider; the window
(`app/usagewin.go`) loads each provider in its own command, keeps the results on the model for the session, and refreshes
anything older than a minute.

## Opening files and links

`o`, `gx`, `gf` and `O` (`app/opencursor.go`) find every file and link in the entry's whole text (`openable.Find`) and take the
one that holds the run of characters under the cursor (`Target.Contains`), so a link wrapped over rows is whole whichever row
the cursor is on. A path is resolved off the update loop (`openPathMsg`): it follows
symlinks first, then refuses the state folder and the secrets file, hard links included. `app/openfile.go` starts the editor
with `<editor> +N -- <absolute path>`: the path is last, absolute and after `--`, so a name such as `+q.txt` or `-c.txt` is
a file. In tmux the pane is made by `internal/pane`, which refuses one argument (tmux would run it through a shell). For a
second file Neovim is started with `--listen <socket>` in creampi's runtime folder (mode 0700) and given the file with
`--remote` and the line with `--remote-expr 'cursor(N,1)'`; creampi never sends keys. The pane's life is watched so its
socket is removed when it ends. This was checked against real tmux, Neovim and terminal-browser.

## The agent knows it runs in creampi

At start `cmd/creampi` (`guideEnv`) writes the `creampi` skill for this build under `~/.local/share/creampi/skills/<version>/` and
gives the folder to Pi in `CREAMPI_SKILL_DIR`, unless `agentGuide` is `false`. The companion reads the variable at load and
deletes it from `process.env`, as it does the socket and token, so no tool or subagent sees it. It returns the folder from
`resources_discover` (`skillPaths`) and, in `before_agent_start`, adds a `creampi` entry to `systemPromptOptions.sections`, but
only while the skill itself is still among `systemPromptOptions.skills`, so a session that switched the skill off (the Skills
tab's `o`) loses the note with it. Pi's `skills` setting does not filter a skill an extension supplies (checked with Pi 1.3.0,
1.4.0 and 1.5.0), so the Skills tab answers `u`, `p` and `enter` on this skill with a pointer to the *Agent guide* setting.

## Starting

The window never waits for Pi. `main` builds the model, calls `SetStarting` and runs the program; `piProcess.start` does the
rest on its own goroutine: `planPi` decides which Pi runs and with which extensions (downloading creampi's own when they are
missing, with progress as `StartingMsg`), `proc.Start` waits for Pi's `get_state` and the bridge's hello, and `StartedMsg` brings the
backend. Until then `bootUpdate` (`app/starting.go`) handles keys and pastes for the prompt only and keeps every other message in
order. A prompt sent early goes out when both the history and the commands have been read, because "/name" can only be told
from a prompt when the commands are known. A failed start closes the window and `main` prints why.

creampi's own set is loaded with `--no-extensions` and one `-e` per extension, the companion first. Pi's built-in extensions
(MCP, code mode, tool search, llama.cpp) are named too, because `--no-extensions` would drop them; one the settings switch off stays off.
Skills are named one by one (`--skill`) so a package does not bring skills nobody asked for. `PILENS_DATA_DIR` gives pi-lens a
folder per project: with one folder for all it looks for every project on disk at each start, on Pi's only thread.

## What shell commands change

`internal/snapshot` keeps, for each git repository a session works in, the files that differ from HEAD and what they hold (up to
256 KB each). The state before a command is the one taken after the previous tool, or at `agent_start`; a repository named for the first
time in a command is read when the model has finished writing that command (`toolcall_end`). Reading at `tool_execution_start` would
be too late: Pi runs the command as it says so. All of it runs on one goroutine in the order asked. A file that was clean before is read
from the old HEAD, and files a command changed and committed in one go are found from the commits made since the first state.
Paths that `edit` and `write` calls touched meanwhile are left out, because their rows show the diff. The result is put on the tool row
(`ToolRow.SetChanges`) and in the turn's `TurnFiles` block; `Model.shellFiles` gives it back to rows made again from the session file.

## Secrets

`internal/secrets` holds the secrets file (`Vault`: parse, patch-and-rename writes, change detection), the name rules, the
redactor and the `Syncer` and `Broker` that talk to the extension. `cmd/creampi` builds the vault from the agent folder's key
(`agentdir.FolderKey`) and gives Pi's environment as a function (`proc.Spec.EnvFn`), read at every start, restart, crash recovery and
fork; shell sessions get the same overlay. While Pi runs, the extension holds `process.env` equal to the complete set creampi
sends (`env.sync`, after every bridge hello, joined to the hello barrier so a turn started by a notice cannot run before the
variables are in, and after every change), remembering each variable's earlier value so a removed secret gives it back.
`request_secret` (always registered) asks creampi over `secret.request`; the `Broker` applies the rules (name, one at a time,
8 per session, declined after two refusals), asks the user through the secret field (`internal/ui/app/secretfield.go`), saves,
syncs, and only then answers `set`. Messages for the UI that arrive before Pi is up (the bridge's first greeting does) wait in an
outbox and are delivered in order after `StartedMsg`; without that the extension would never get the secrets of a file that already
existed. The bridge server routes requests by method prefix (`shell.`, `secret.`), and a handler's
context ends when its connection does, so a request left waiting on the user is cancelled with the connection.

Values are kept from the model by the extension (`context` event, which rewrites every message just before a model call;
`session_before_compact` and `session_before_tree`, which rewrite what is about to be summarised, because those requests do not
pass `context`; and `tool_result`, which keeps tool results out of the session file) and from the screen and logs by creampi itself (Pi events,
history, toasts, notices, crashes, the debug log).

## Who typed a prompt

A prompt typed in creampi reaches Pi over RPC, like a prompt any program sends. So that a tracing extension can tell
them apart, creampi asks its companion extension (method `input.typed`, feature of the same name) to mark the prompt
before sending it, waiting at most a second. The extension keeps the marks on the Pi process's global object under
`Symbol.for("pi.input.actor")`: `{ client: "creampi", typed: Map<sha256 hex of the text, epoch ms> }`, at most 50,
each for ten minutes. Only hashes are kept and nothing leaves the process. Steers, follow-ups and extension commands
are not marked (they do not start a turn). A reader should hash the text Pi received as `input`, before skill or
template expansion. The Langfuse plugin records it as `input_actor` and tags the trace `client:creampi`.

## Policy and small screens

- **Model providers** (`app/modelpolicy.go`): provider kinds and the picker's order, hiding and labels come from a policy with
  built-in lists and a `models` override in the config. `modelFrame` records the model behind each selectable row
  (`pickRows`) and `chooseModel` reads that row, never a lookup by label.
- **Small screens**: the minimum is `layout.MinCols`×`MinRows` (40×10). Dialogs (`dialog.fitHeight`) and the overlay windows
  (`app/overlay.go`: usage, sign-in, pop-up) shrink in a fixed order, always leaving the mode line, and `dialog.FitHelp`
  shortens a help line from its middle. `TestEveryScreenFitsExactlyAtSmallSizes` renders every screen at many small sizes and
  checks rows, widths, the mode line and the way out.
- **Extension updates** (`app/updatecheck.go`; only when Pi runs with its own extensions) trigger the existing `checkUpdates` early and on a timer; `/update` is
  `runPkg(update all)`.

## Layout

`internal/ui/layout` turns a window size and the heights of the optional rows (queue, blocks above the prompt, status,
below) into rectangles for the chat, prompt, sidebar and mode line. A block above the prompt must report exactly the
number of rows it draws, because the layout asks on every frame and every mouse event. The chat is never squeezed
below three rows. The tests assert that every rendered screen has exactly the requested number of rows and that no row
is wider than the terminal.

## Where to read more

- `AGENTS.md` for the short version aimed at coding agents working on this repository.
- The user guides in `docs/` (usage, configuration, extensions) for what creampi promises.
- Pi's own documentation, installed with Pi, before touching anything on the Pi side.
