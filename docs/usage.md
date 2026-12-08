# Usage

## The screen

```text
+-----------------------------------------------+-----------+
| chat: your prompts, the model's replies,      | sidebar   |
| tool calls, thinking, images                  | the name, |
|                                               | changes,  |
|                                               | problems, |
|                                               | skills,   |
+-----------------------------------------------+ status    |
| OpenSpec block / subagent block (when active) |           |
| status line: toast, compacting, subagent counts |         |
+-----------------------------------------------+           |
| prompt                                        |           |
+-----------------------------------------------+-----------+
| mode line: INSERT  ~/folder  ⎇ branch      model  context  cost |
+-----------------------------------------------------------+
```

**Each fact is said once.** The folder, the branch and its diff counts, the model, the reasoning level, the context
use, the token rate and the session's cost are on the mode line, so the sidebar and the details panel do not repeat
them. They show what the mode line cannot: the session's name, the totals of what changed, what is wrong and which skills
are on, and the extensions' status entries.

- **The sidebar** (from 120 columns and 30 rows) opens with a banner in Crush's manner: a band of `╱`, creampi's
  **logo** (a π of blocks, a cream bar over pink-and-teal legs) with `creampi`, the Pi profile and the version beside it,
  and a band again. From **150 columns** the sidebar widens to 58 columns; below that it is 32. The banner is the same at
  both widths. On a screen under 40 rows it is the name, then the profile and version, without the logo. Under the banner
  come the session's name and, when the repository has more than one worktree, the worktree line (`⌥ dev-152 · 3
  worktrees`), then three sections that each have a **rule ending in the command that opens its full view**, a **totals
  line** and its first **five entries** (`+N more` counts the rest):
  - **Changes** (`/diff`): `34 changed · 2 new · 3 deleted`, then the files git says changed, as `git status` shows them,
    by their path under the repository. A file is *new* when it was added or is untracked, and a rename counts as
    changed. `M` modified (yellow), `A` added (green), `D` deleted (red, dimmed), `R` renamed and `?` untracked (blue),
    each with the lines it gained (`+12`, green) and lost (`−3`, red) at the right. Outside a repository it lists the files
    the agent's tools wrote, by their path under the folder. Enter (or a click) on a file puts `@path` in the prompt.
  - **Diagnostics** (`/problems`; with pi-lens, `creampi extensions install lens`): `5 errors · 10 warnings` in red and
    yellow (`✓ no problems` when it is clean), then each file with a red `✗` (it has errors) or a yellow `!` (only
    warnings) and its `2E`/`1W` counts. Enter on a file puts `@file:line` in the prompt.
  - **Skills** (`/skills`): `20 loaded · 5 off · 12 from the project`, then the first five loaded skills, the project's
    first. Enter on a skill opens its switch in the Extensions window.

  The totals line is selectable like an entry: with the sidebar focused, **Enter on it opens the full view** (the diff
  viewer, the problems window, the Skills tab). After these come **Status** (what extensions say about themselves, one
  plain line each), the open **shell sessions**, and any extension that failed to load, under **Problems**.
- On a narrow terminal the sidebar gives way to a one-line **header**: a one-row version of the logo, the **Pi profile**
  you are running (`default` for the default one), the **session's name** (its first prompt until it has one) and, at
  the right, the number of open shell sessions when there are any (`2 shells`) and the `ctrl+d` key that opens the details.
  `ctrl+b` switches between header and sidebar.
- **The details panel** (`ctrl+d` from the prompt, or `alt+d`) takes the header's place. It is edged above and below with
  a band of `╱`, and the upper band ends with the shell count and the key that closes it. Beside the logo it shows the
  session's name, creampi's version and the profile with the **status entries** at the right, and three **totals blocks**
  (Changes, Diagnostics, Skills) with the same totals and commands as the sidebar. It shows no entries, so it is ten rows
  tall at 100×30 whether one file changed or a hundred; on a shorter screen it gives up its blank rows, then the logo, then
  the second line of totals, and at 40×10 it is five rows with the totals on one line. With the keyboard in it (`SIDE`),
  `j`/`k` move between the blocks and **Enter opens the highlighted block's full view**; `esc`, `h` and `alt+d` give the
  keyboard back to where it was.
- **`alt+d` is one key to the details**, from the prompt or from the chat: in the sidebar layout the keyboard goes to the
  sidebar, in the header layout to the details panel (opened if it was closed). `alt+d` again, or `Esc`, gives the
  keyboard back to where it was and closes the panel if `alt+d` opened it. `Tab` still only switches between the prompt
  and the chat, and `ctrl+w l` still goes from the chat to the details. On macOS, send Option as Alt (Terminal: *Use
  Option as Meta key*; iTerm2: *Esc+*; Ghostty: `macos-option-as-alt = true`). Deleting the next word in the prompt is
  `alt+delete` (it was also `alt+d`).
- **`/problems`** opens a large window of everything wrong that creampi knows of: first the extensions that failed to
  load, then every error and every warning pi-lens reported, errors first, each with its file, line and message. `j`/`k`
  move, `/` searches, `g`/`G` jump, and **Enter puts `@file:line` in the prompt** and gives the prompt the keyboard. Without
  pi-lens (and with nothing failed to load) it says diagnostics come from the pi-lens extension and opens nothing.
- **`/notifications`** opens a large window of what Pi, its extensions and creampi announced: extension and Pi
  updates, skills defined twice, a folder too large to index, a failed reload, and the like. They are kept out of the
  conversation. The header (or the sidebar, under the session) shows **`◆ N`**, the number that arrived since you last
  looked, in the colour of the worst of them; on the start screen a line says how many there are. Newest first; the
  same notice again is counted (`×3`) instead of listed twice. `j`/`k` move, the right pane shows the whole text, `/`
  searches, **`y` (or Enter) copies the highlighted one and `Y` copies every one shown**. Opening the window clears the
  count. A warning or an error also shows as a toast for a few seconds while you are in a chat.
  **Failures land here too** (they used to be only a line in the chat):
  - a **subagent run that failed**: `reviewer subagent failed: <the error's first line>`. creampi reads pi-subagents'
    completion message (which has no status field, so its text is read), the run snapshot and a foreground call's result,
    and announces each run once (a run first known without its error is completed when the error arrives, without a
    second toast);
  - a **model error Pi gave up on**, when the run ends: `model error (<category>) <provider>: <first line>`. The category is
    `version too old`, `auth`, `rate limit`, `quota/billing`, `overloaded` or `other`; `auth` adds "log in again: /login" and
    `version too old` says to update Pi or the login extension and to load it for subagents too. An error Pi retried and got
    past, and a run you aborted, announce nothing;
  - an **extension that threw** while the session ran, once per extension per session (as a warning).

  Failures in a session you resume are marked in the chat but not announced again. With the `healthFile` setting
  (see the configuration guide), the alerts of an outside health check are added here at start too.
- While a turn runs, a bright spot travels along the header's fill, or along the lower band of the sidebar's banner. It is
  still when nothing runs and with *Reduced motion* on, and it costs no redraws when idle.
- **Icons** (Settings → Appearance → *Icons*, or `"glyphs"` in the config file): `unicode`, the default, draws what
  creampi always drew. `nerd` adds an icon before each kind of tool in the chat (a file for `read`, a terminal for `bash`, a
  pencil for `edit`, …) and before each sidebar section's title. It needs a Nerd Font, in its "Mono" variant so each icon
  is one cell wide. The marks for a state (`✓`, `×`, the spinner), the branch mark and the lines of boxes are the same in
  both sets, and copying a tool row skips the icon.

Before and after of the sidebar, the header and the details panel, in [`images/`](images): `sidebar-before.png` and
`sidebar-after.png`, `header-…`, `details-…`.

- **Small terminals work.** creampi needs only 40 columns by 10 rows (below that it says so). In a split tmux pane or a
  short window every screen still fits: windows give up their title, spacing and list rows before they would cover the
  mode line, and a help line that is too long drops its middle and keeps the way out (`esc close`).
- A session with nothing in it shows a start screen (the logo with `creampi`, its version and what it is beside it, then
  model, folder, profile, MCP servers) instead of an empty chat.

The logo is drawn with whole blocks and no background colour, so it looks the same in any terminal. On a light
terminal the cream is caramel and the pink and teal are deeper (creampi asks the terminal for its background colour at
start; when it does not answer, the theme's background decides). With colours off (`NO_COLOR`) it is plain blocks, and
the header's one-row logo shows its legs as full blocks. The files for the README and the favicon are in
[`assets/brand`](../assets/brand/README.md), drawn from the same grid.
- The bottom row is the **mode line**, in the manner of nvim's. A coloured block names the mode (see below), then
  come the folder and the branch; at the right the model and, as a segment of its own, the reasoning level
  (`◇ high`), the number of compactions, `↑ N` when N extension updates are available (see *Extension updates*), the
  token rate, the context use, **the session's cost so far** (`$4.12`, shown once Pi reports one) and, while a turn
  runs, its elapsed time. The token rate is the model's writing speed: while a reply streams, its tokens over its own
  time; when the turn ends, the average over the replies, without the time tools ran. The context use and the cost
  are asked again after every reply, so a long turn shows them as they grow. The prompt box's border carries no label: the model is said once, here. When the row is too
  narrow whole segments drop, least important first: the token rate, the compactions, the update count, the diff counts
  and the reasoning level, the folder, the branch, the cost, and the model last.
  Settings → Appearance → *Mode line glyphs* switches between powerline separators (the default, for a patched
  "Nerd" font) and plain spaces; `creampi doctor` says the same.
- **`ctrl+/` shows the keys of the place you are in** (the prompt, the chat, the sidebar, or the open window), as does
  `F1`, and `?` in the chat and the sidebar. `j`/`k` are listed only where they move. (Some terminals send `ctrl+/` as
  `ctrl+_` or `ctrl+7`; all three work.) Settings → Shortcuts lists every key.
- While a turn runs, the prompt's `❯` becomes the busy spinner and the mode line shows the turn's time.
- **Diff counts.** Next to the branch on the mode line creampi shows how
  much the branch changed, like `+20.9k −518`: the commits since it left the default branch, plus staged, unstaged
  and untracked (not ignored) changes. On the default branch itself only uncommitted changes count. The numbers refresh
  within two seconds of a file-changing tool (`edit`, `write`, `bash`) finishing, when a turn ends, and when the
  terminal regains focus; nothing is shown when there is no change, when the folder is not a git repository, or when
  git was too slow. On a narrow row they are dropped before the branch name. **Click them to open the diff viewer.**

## Modes

| Mode | When |
|---|---|
| `INSERT` | The prompt has the keys |
| `NORMAL` | The chat has the keys |
| `SIDE` | The sidebar, or the header's details panel, has them |
| `SEARCH` | You are typing into a window's search |
| `COMMANDS`, `SESSIONS`, `MODELS`, `SETTINGS`, `FLEET`, … | A window is open |
| `SHELL`, `BTW` | A shell session or a side question fills the screen |

The external editor (`alt+e`) takes the whole terminal while it runs, so creampi shows no mode for it.

## Focus: prompt and chat

Two places take keys. `tab` switches between them.

| In the prompt | |
|---|---|
| `enter` | Send. While Pi is working it steers the turn |
| `ctrl+j` | New line (`shift+enter` too in terminals that can tell it apart) |
| `esc` | Stop the running turn |
| `alt+e` | Edit the prompt in `$EDITOR` |
| `ctrl+v` | Paste an image from the clipboard (its text when it holds no image) |
| `@` | Complete a file path |
| `/` | Complete a command, skill or prompt template |
| `ctrl+c` | Clear the prompt; press twice to quit |

| In the chat (NORMAL) | |
|---|---|
| `h` `j` `k` `l` / arrows | Move a cursor over the text, one character or line. The view scrolls to keep it two lines from the edge |
| `w` `b` | Next or previous word |
| `0` `$` | Start or end of the line |
| `gg` `G` | Top, or bottom (`G` follows new output again) |
| `ctrl+d` `ctrl+u` | Half a page down or up |
| `pgdn` `pgup` | A page down or up |
| `J` `K` | The first line of the next or previous message or tool row |
| `]` `[` | The first line of the next or previous prompt or answer, over the notes between tool calls. From inside a long answer, `[` goes to its start first |
| `)` `(` | The same, stopping at every note too: the smallest step |
| `}` `{` | The next or previous prompt: the largest step. All six extend a selection |
| `ga` | Annotate this turn's Langfuse trace (see *Annotating a turn's Langfuse trace*) |
| `gO` | An outline of the conversation (also `/outline`): its prompts and answers (`n` adds the notes), `/` filters, `enter` goes there and opens a folded turn first |
| `v` `V` | Select by character or by line, and extend it with any motion |
| `y` | Copy the selection and end it. `yy` copies a line, `yip` a paragraph |
| `Y` | Copy the whole message or tool row under the cursor, folded or not |
| `space` | Expand or fold the message or tool row under the cursor |
| `enter` | Open the message or tool row under the cursor in a window of its own (see *Selecting an entry and opening it*) |
| `zR` `zM` | Expand every tool row, or fold them all back |
| `o` | Open what the cursor is on: a picture, a link, or a file path (at its line when it has one). A tool row of one file opens that file. See *Opening files and links* |
| `gx` `gf` | Open only a link, or only a file |
| `O` | List every picture, link and file in the message, and open the one you pick with `enter` |
| `p` | The same as `enter` |
| `ctrl+w l` / `ctrl+w h` | Go to the sidebar (in the header layout: the details panel, with a highlighted entry; `j`/`k` move, `enter` acts) / come back |
| `i` `a` | Back to the prompt (they end a selection too) |
| `esc` | Cancels a half-typed command (`g`, `z`, `y`, `ctrl+w`), then a selection, then the open details panel, then goes back to the prompt |

The cursor sits on a character of the text, never on a message's bar or the margin. A line with no text (the gap between
two paragraphs) is somewhere it can stand, at column 0. Nothing is marked as selected until you press `v` or `V`. The mode
line shows `NORMAL`, and `VISUAL` or `V-LINE` while you select.

While you read with the cursor above the last line, new output does not move the view or the cursor. With the cursor on
the last line (after `G`) the view and the cursor follow the end. With the prompt focused the chat follows the end as
before.

A copy is always plain text: soft-wrapped lines are joined into one (a long URL or CJK text cut by the wrap is joined
without a space), real line breaks and paragraph breaks stay, a nested list or code keeps its indentation, and the
left margin, bars, borders and trailing blanks are left out. Each message or tool row starts on a line of its own.

## Global keys

| Key | Opens |
|---|---|
| `ctrl+p` | The commands dialog (every creampi command, searchable, with its key) |
| `ctrl+l` | Model picker |
| `ctrl+t` | Reasoning level |
| `ctrl+s` | Session browser |
| `ctrl+f` | Subagent fleet |
| `ctrl+r` | Prompt history, from the prompt (see [Prompt history](#prompt-history)) |
| `ctrl+b` | Sidebar / header |
| `alt+b` | A side question that does not touch the conversation |
| `ctrl+o` | Attach to a shell session |
| `alt+shift+p` | Spawn an agent (pi, codex, claude or cursor) in a shell session |
| `ctrl+/` / `F1` | The keys of the place you are in |
| `F2` | Settings |

## Windows: one way to move

Every list window (commands, sessions, models, worktrees, Settings, the fleet, ...) moves the same way:

| Key | |
|---|---|
| `j` `k` / arrows | Move the highlight |
| `h` `l` / `tab` | Switch tabs |
| `g` `G` | First or last row |
| `ctrl+d` `ctrl+u` | Half a page |
| `/` | Start searching. Type to filter; `enter` chooses; `esc` leaves the search and keeps the filter; `esc` again clears it |
| `enter` / `esc` | Choose / close |

A window opens with its search idle, so letters are keys, not search text. Opening the commands dialog with `/` from an
empty prompt therefore needs a second `/` to search (`//compact`). A window's own actions are plain letters too: the
session browser has `s` (sort), `n` (named only), `r` (rename) and `d` (delete); the worktrees window has `n` (new) and
`d` (remove). Delete and remove still ask first.

In the commands dialog a search looks in all three tabs (Commands, Skills, Prompts): the showing tab's matches come
first, then the others'. A row from another tab is labelled on the right: `skill`, `prompt`, the command's source, or
`command`.

### Keys that moved

| Before | Now |
|---|---|
| `ctrl+g` (help) | `ctrl+/` or `F1` |
| Typing in a window filtered it at once | `/` first |
| Session browser `ctrl+s` `ctrl+n` `ctrl+r` `ctrl+d` | `s` `n` `r` `d` |
| Worktrees `ctrl+n` `ctrl+d` | `n` `d` |
| `esc` in the sidebar went to the prompt | goes to the chat first |
| `l` in the header layout switched to the sidebar layout | `ctrl+w l` opens the details panel and leaves the layout alone |
| Chat `d` `u` | `ctrl+d` `ctrl+u` (half a page) |
| Chat `f` `b` | `pgdn` `pgup` (a page); `b` is now "previous word" |
| Chat `e` | `zR` expands every tool row, `zM` folds them |
| Chat `l` | `ctrl+w l` goes to the sidebar; `l` moves the cursor right |
| Chat `y` (copy the message) | `Y`; `y` now copies a selection (`yy`, `yip`) |
| Chat `J` `K` selected a message | they move the cursor to the first line of the next or previous one |
| `ctrl+d` in the chat toggled the details | pages half a page; from the prompt it still toggles them |

## Mouse

The mouse is on by default and can be switched off in Settings → Appearance.

- **Wheel** scrolls whatever is under the pointer: the chat, the sidebar, or a window's list or side pane.
- **Click** selects a row in an open window (a second click acts as `enter`), expands or collapses a tool result, opens
  the OpenSpec or subagent block above the prompt, and focuses the prompt or the chat, with the cursor on what you
  clicked. A click never scrolls the chat, even when the message starts above the view or is taller than it, and a
  row you expand stays on its screen row.
- **Drag in the chat** highlights text only (never the margin, the bars or the padding after a line). Letting go
  copies it as plain text, as described above, and shows a toast. The highlight stays until you press a key or start
  another.
- **Double click** selects a word and **triple click** a whole line, however many rows it wrapped onto (on a row that
  a click toggles, such as a tool result, every click still toggles it; use a drag to select inside it).
- **Drag past the top or bottom edge** scrolls the chat while you hold the button, so a selection can span more than
  one screen. **The wheel while the button is held** scrolls too and carries the end of the selection to the text under
  the pointer. New output does not move the view while the button is held.
- **Scrollbar.** A thin bar at the right edge of the chat shows where the view is in the whole conversation (its
  column is reserved, so the text never reflows when it appears). Click the track to jump there, or drag the thumb.
  The thumb is the accent colour while the chat has the keys.
- **Shift+drag** still selects with the terminal itself in Ghostty, kitty, foot, alacritty and WezTerm.
- A shell session shown full screen does not capture the mouse, so its program and your terminal keep it.

## Reading a turn

- **Tool rows** show the tool, its main argument and the time it took. How much output shows depends on the tool
  density setting (compact, balanced, verbose). A failed call always shows its error.
- **Edits and writes** show a diff built from Pi's result, or from the call's arguments when Pi sent none.
- **Notes and the answer.** What the agent writes before a tool call is a *note*: it sits on the work's rail behind a `›`, one
  step dimmer than the answer, with no blank line around it, so the work reads as one block. The last text of the turn is its
  *answer*, drawn apart and in full brightness. Text still arriving is drawn as an answer and becomes a note when a tool call
  follows it. Copying, selecting and the message window treat a note as ordinary text: the `›` and the rail are never copied and
  the cursor never stands on them.
- **Thinking** shows as a short label that opens on a click or `space`. Settings can show reasoning as it streams.
  The open reasoning text is italic, so a font with cursive italics (for example Maple Mono NF) sets it apart from
  the answer; the label stays upright.
- **A finished turn folds** its tool rows, its notes and the reasoning between its first tool and its answer into one summary
  line (`foldTurns`: `6 tools · 2 notes · read 3 · edit 2 · 41s`), so a finished turn reads as its prompt, one line of work and
  its answer. Click the summary, or select it and press `space`, to open the turn. A turn with a failed tool does not fold, and
  its notes stay on screen.
- **A rail** on the left joins the tool rows of one turn, and colours dim as rows finish.

## Subagents

When pi-subagents runs in your Pi (add it to a profile with `creampi extensions install subagents`, see [Optional extensions](extensions.md)), creampi shows its work in three places.

**The inline row.** A `subagent` call is one row that updates as Pi sends progress (the layout below is illustrative; widths and wording adapt to your terminal):

```text
⠹ subagent  workflow · 2 children                                  1m24s
  waiting for 2 subagents · 1m24s ⠹
  ◐ a reviewer · fake-1 · 1m24s · 34.0k tok · 6 tools
      task  review the module
      now   read module.go (3s)
      said  here's my export list
  ◐ b tester · fake-1 · 1m20s · 12.0k tok · 4 tools
      task  run the tests
      now   bash go test (12s)
```

- While any child is going, the row says it is **waiting**, with a spinner and elapsed time. The parent has not
  finished.
- Each running child shows its task, the tool it is using with that tool's own timer, and its latest output line.
- A finished child collapses to `✓ name · tokens · cost · duration` with a short output line, and the call ends with
  a total line. Expand the row for the full result.
- With more than four children, or with compact tool density, each child takes one line.
- Elapsed times keep counting between updates.

**The pinned block.** Above the prompt, a block lists this session's background children, one to a line:

```text
Subagents · 1 needs attention · 2 running ─────────────────────────────── 3.7k tok · ctrl+f
 ! ux-design        needs attention · Which of the two layouts should I draw?    1m24s  1.1k
 ⠹ money-design     edit src/lib/money/fees.ts                                   1m24s  1.6k
 ⠼ crypto-research  Research payout rails                                          58s   986
 ✓ scout            done · three files mapped                                    2m14s 14.2k
```

- The title says how many children are in each state, what they have spent together, and the key for the fleet.
- A running child's mark turns. After its name comes what it is doing: the tool it last called and on what, else the
  last thing it said, else its task. Then how long it has run and the tokens it has spent.
- A child that needs you is listed first, in the warning colour.
- A child that ends stays for a moment with how it ended and its last line: ten seconds after `✓ done`, thirty after
  `× failed` or `■ stopped`. Then it leaves, and the block with it when it was the last.
- creampi reads the children's status files once a second while the block shows, so the lines stay current when no
  turn is running. Only runs that can still be going are read.
- Click a child's line to open the fleet on that child, or the title to open the fleet as it is. The block shows
  `+N more` when the terminal is short, and drops the tokens, then the activity, when it is narrow.
- While a foreground subagent row is on screen the block is its title alone, so the same thing is not shown twice.
- While the block lists children, the OpenSpec block above it is one line.

**The fleet window** (`ctrl+f`, or the palette). It lists this session's runs, and other sessions' runs in the same
folder read-only, with state, age and children. The right pane tails the selected child's transcript. Keys inside:

| Key | Action |
|---|---|
| `s` | Send a steering message to the selected run or child |
| `i` | Interrupt it |
| `x` | Stop it (asks for confirmation) |
| `r` | Refresh |
| `[` `]` | Scroll the transcript |
| `a` | Open the Subagent agents window |
| `esc` | Close |

`ctrl+f` opens the fleet on the child that needs you, when one does. Where the pinned block is not on screen (the
start screen, or a terminal too short for it), the status line shows `◈ N running` and, in a warning colour,
`! N need attention`; a click on either opens the fleet. A run needing attention while the
terminal is unfocused raises a desktop notification. The **Subagent agents** window (palette → *Subagent agents*, or
`/agents`) shows how each agent is set up and lets you change it; changes are written as pi-subagents' own
`subagents.agentOverrides` in Pi settings and take effect at the next subagent launch.

## Panels and dialogs

Open them with `ctrl+p` (the *Commands* tab) or their key.

| Window | What it does |
|---|---|
| Sessions | Browse, search, resume, rename, fork and delete sessions. Your own live session is marked, other live ones are locked |
| OpenSpec changes | See each change's artifacts and progress, and act on it. A block above the prompt shows the active change |
| pi-lens reports | Diagnostics and lens reports, and the files they came from |
| Worktrees | List, create, switch to, move and delete git worktrees. A new worktree is `.worktrees/<name>` on a branch of that name (behind `worktrees.branchPrefix` if you set one), from the remote's default branch |
| Subagent fleet / agents | See above |
| Settings | Appearance, session options, models, skills, packages, MCP servers, memory and a key list, in one screen with one **Apply** step |
| Skills, Extensions, MCP, Tools, Memory | The same data as Settings, as focused windows |
| Side question (`alt+b`) | Ask a read-only second Pi without changing the conversation |
| Shell sessions | Attach to, take over, or end the shells and agents the model started with `interactive_shell` |

Settings changes are scoped (this session, this project, or the whole profile) and applied together, so Pi is reloaded once.

## Memory

The Memory window (`/memory`) lists the memory files pi-memory keeps (long-term memory, the scratchpad, the daily logs)
with their size and age, and searches them (`/`). It says **how many files there are and how large they are**
together, and what went into the last model request:

- the memory text that was sent, with its size (`CUT` when pi-memory's limit cut it);
- *nothing has been sent yet in this session* before the first request;
- *pi-memory is not loaded* when a request went out with no memory block because the profile does not have pi-memory;
- *needs the companion extension to see what was sent* when creampi's companion is not connected. In that case it does not
  say nothing was sent, because creampi cannot tell.

**Enter on a file, on the injected block or on a search hit opens it in a reader.** The reader is the message window
(see the next section) with a document in it: every line is **wrapped to the window and never cut**, Markdown is
rendered, `j`/`k`, `ctrl+d`/`ctrl+u`, `g`/`G` and the wheel scroll, `/` searches inside the text (`n` and `N` go to the next
and previous match, the title counts them), `f` keeps only the lines that hold a word, `v` selects lines and `y` copies them,
`r` shows the text as it is written, `Y` copies the file's path, and `enter` quotes the text (or the selection) into the
prompt, which closes the memory windows. A search hit opens the file at its line. `esc` goes back.

creampi never writes to a memory file: it reads them, and pausing memory for a session only changes what is sent.

## Selecting an entry and opening it

This is Grok Build's way of working through a conversation, built on the chat cursor. With the chat focused
(`tab`), the **entry the cursor is in** (one message, one tool call) is framed in the left margin with a bracket, and
`J`/`K` jump from entry to entry:

| Key | Does |
|---|---|
| `J` `K` | Select the next or previous entry |
| `space` | Fold or unfold the selected entry (a folded turn of tool calls unfolds into its calls) |
| `enter` (or `p`) | **Open the entry in a window of its own** |

The window shows the entry's whole output at the full width the screen allows (a folded turn opens as the tool calls it
hides), titled with the call (`$ seq 1 40`, `read /path/file.go`) and scrolling on its own (`j`/`k`, `ctrl+d`/`ctrl+u`,
`g`/`G`, the wheel). The mode line shows `MESSAGE`. A reply still being written keeps growing in it. Keys in the window:

| Key | Does |
|---|---|
| `enter` | **Quote** the entry, or the selected lines, into the prompt as `> ` lines, and go to the prompt |
| `/` then text, `enter` | Search; matching lines are marked, `n` and `N` go to the next and previous, the title counts them |
| `f` then text, `enter` | Filter: show only the lines that hold the text |
| `v` | Select lines (`j`/`k` extend), then `y` copies them and `enter` quotes them |
| `y` | Copy the selection, or all of it, as plain text; the window stays open |
| `w` | Wrap long lines, or cut them with `…` |
| `r` | (messages) show the text as the model wrote it, markdown and all |
| `Y` | (tool calls on a file) copy the file's path |
| `esc` | Leave a selection, then clear the search or filter, then close. `q` closes at once |

The footer always lists the keys that work now. On a line that is not an entry (the rule that names the model),
`enter` says so and opens nothing; with a `v`/`V` selection active in the chat, `enter` does nothing there.

## Opening files and links

Put the cursor on a file path or a link in the chat and press `o`.

- **A file** opens in your editor (`$VISUAL`, then `$EDITOR`, or the *External editor* setting), at the line when the
  path has one (`internal/app/hello.go:3`, `hello.go:3:9`, `hello.go#L3`). In **tmux** it opens in a pane **to the
  right** of creampi (or below, see *Panes open* in Settings) and the keyboard goes to it. Outside tmux creampi hands
  over the terminal and comes back when the editor exits. A relative path is looked for from the session's folder,
  then the repository's top; `~/` is your home folder. A path that does not exist says so, and nothing opens.
- **A second file** goes to the same editor when it is Neovim (a running Neovim takes it with `--remote`, whatever
  you are doing in it; no keys are sent to it). Any other editor gets a new pane below the first.
- **A link** (`http://` or `https://`, a trailing `.` or `)` left out; a link wrapped over several lines is whole)
  opens in the system's browser, or in **terminal-browser** when *Links open in* is set to it: as a new tab in one
  already open in this tmux window, otherwise in a new pane. terminal-browser needs tmux and being installed; when it
  does not, creampi opens the system browser and says why.
- **`gx`** opens only a link and **`gf`** only a file. **`O`** lists everything a message points at, so a message
  with six files can be worked through from one list.
- **The secrets file and creampi's state folder do not open from the chat**, even through a symbolic link: use
  `/secrets`. A name the agent wrote is only ever given to the editor as the file to open, after `--`; it is never run.

On a tool row with one file (`read`, `edit`, `write`), `o` opens that file when the cursor is on no path of its own.
Over SSH, see *Over SSH* in the configuration guide for which setting to choose for links.

## What fills the context: `/context`

`/context` (also in the commands dialog) shows what fills the model's context window and what each skill and tool
costs, so a project can turn off what it does not use.

- The top line is **Pi's own measurement**: tokens in use of the window. Right after a compaction Pi does not know it
  yet, and the window says so.
- **In every request** lists the system prompt, each project context file (`AGENTS.md`), the skills list, the tool
  declarations, the injected memory and any section an extension added; **The conversation** lists your prompts,
  the answers and the tool results. Each part has a size and a bar of its share of the window, largest first.
- **Every size is an estimate**, marked `~`: characters divided by four. The row **Not accounted for** is Pi's total
  minus the parts, and nothing is adjusted to hide it. If the parts add up to more than Pi's total, the row says by
  how much.
- **Skills** and **Tools** list each one with what it adds to every request, largest first. **Enter** on one goes to
  its switch in the Extensions window, with it highlighted: `p` turns a skill off for the project, `u` for the user,
  `o` for this session.
- The system prompt, context file and tool sizes come from creampi's companion extension and are measured from the
  first request, so a new session shows only the skills until you send a message. Without the companion, or with one
  too old to report them (`creampi install` updates it), the window shows Pi's total, the conversation and the skills it
  can measure itself, and says what is missing. When the model's request format is one the companion cannot read, the
  tools' sizes are shown as unknown.
- creampi uses only **names, paths and sizes**. No text of the prompt, a context file or a tool's declaration is kept,
  logged or shown.

## Choosing a model: which provider

The same model is often offered by a subscription you pay for and by a provider that bills per use (Grok 4.7 can come
from `xai` and from a key-based reseller). The model picker (`ctrl+l`, `/model`) therefore:

- lists **subscription** providers first, then providers used with an API key, then the fallbacks (`openrouter` unless
  you name others), and says on every group's header which kind it is. A subscription is a provider this profile signed
  in to with `/login`: creampi reads that from the profile's `auth.json`, keeping only each provider's name and kind,
  never a credential. `models.subscriptions` and `models.fallback` in the [config](configuration.md) replace either
  list, for example `{"models": {"fallback": ["opencode-go", "openrouter"]}}` to keep a per-use provider out of the way;
- keeps **OpenRouter** (and any other fallback) to what no better provider offers: a model a better provider also
  offers is left out, and a line under the list says how many. If you want a fallback provider limited to certain
  model families, `models.restrictedTo` in the [config](configuration.md) does that. **`a`** shows what is left out and
  hides it again;
- sends exactly the row you pick: a model listed under two providers is two rows, and each switches to its own
  provider. Only the one that is running is marked `current`.

The same order settles `creampi --model grok-4.7` with a bare id: when more than one provider offers it, creampi asks
Pi who does and passes the first in that order, for example `--model xai/grok-4.7` (a `provider/id` you type, and any `--provider`, are left exactly as given;
an id only one provider offers is Pi's to resolve). The model Pi starts with when you give none comes from its own
settings (`defaultProvider`, `defaultModel`), which Settings → Models saves from the same picker. To change the lists,
see `models` in [configuration](configuration.md).

## Extension updates

Pi shows a "Package Updates Available" notice in its own terminal UI, which is not running under creampi, so creampi asks
the npm registry itself: at start and then every 30 minutes (the registry is asked at most once every six hours; the
rest comes from the cache). While any extension has a newer version the mode line shows **`↑ N`** (a click opens
Settings → Packages), and `/notifications` gets one notice saying so. Nothing is shown when everything is current.

**Pi itself.** creampi also asks `https://pi.dev/api/latest-version`, the address Pi uses for its own notice, and compares
it with `pi --version`. When a newer Pi exists the mode line shows **`↑ pi 1.4.0`** and `/notifications` gets one notice saying
`/update pi` updates it. Pi's own offline switch (`PI_OFFLINE`) turns the check off.

**`/update pi`** (or *Update Pi* in the commands dialog) updates Pi itself, and never without asking. It shows the command it
will run (`pi update --self`, with the `pi` this profile uses), and nothing happens until you choose *Update*. It refuses,
saying why, while a turn runs, while a subagent runs, or while an agent (a `pi` or one of its launchers) runs in a shell
session, because they use the installation that is about to be replaced. After you confirm, creampi stops Pi as a quit does,
runs the command in the window package installs use with its output live, and **starts Pi again on the same session whether the
update worked or not**; the session's lock is held the whole time and the transcript is read again. The command gets creampi's
own environment, never the address or token of its bridge. When Pi answers that it cannot update itself (a package manager
installed it, say) the answer is shown as Pi wrote it, and Pi is running again. Plain `/update` still only updates extensions.

**`/update`** (or *Update extensions* in the commands dialog) updates every extension that can be updated, with its output
in a window, while Pi is idle; then `/reload` loads the new code. When nothing needs updating it says so, how long ago it
checked, and how many extensions it did not check because they are pinned to a version or do not come from npm.

## Profile health

`/health` (also in the commands dialog) lists what creampi found wrong or wasteful in the profile you run, by area, worst
first. Each finding says its state (`attention` or `broken`), what was found, **why it matters** and **how to fix it**, and
**Enter goes where it is fixed**: a tab of the Settings window, `/context`, or (when the fix is a command outside creampi) copies
the command. An area with nothing found is listed as fine in one line, so you can see what was checked.

| Area | What is looked at |
|---|---|
| Profile | what `creampi doctor` finds for the profile: Pi missing or too old, a `settings.json` that is not valid JSON, an installed companion extension that is not this build's; a package given as a local path whose folder does not exist (Pi skips it silently) |
| Extensions | extensions that failed to load; what extensions said when Pi started (a warning or an error, and known notices such as pi-memory's "memory_search requires qmd"); the Langfuse plugin when it is installed and says `langfuse: off (no keys)` (Enter opens the secrets window); when `subagents.defaultExtensions` sets the children's extensions, a package of the main session whose name says it provides a login (`auth`, `login`) that the children will not load (an agent with its own `extensions` list is not checked) |
| Skills | two skills with one name (and which Pi loaded), a skill the settings switch on that Pi did not load, a description that is missing or over 1,024 characters |
| MCP servers | servers that are on and have none of their tools connected, ones that failed when you checked them, ones configured wrongly |
| Tools | a tool that failed three times or more in this session, and more often than it succeeded, with the count and the last error's first line |
| Context | a fixed context (system prompt, tool declarations, skills list, memory) of 30% or more of the model's window, when the companion extension has sizes |

Updates (extensions, Pi) are shown as information at the bottom and are **not** findings: the mode line already shows them.
So is a profile without the tracing plugin (`creampi extensions install langfuse` adds it).
Whatever could not be checked is said too, for example that the context needs a first request and the companion extension.

**The checks only read.** They look at files and at what the session already knows: they start no program, make no network
request, call no model and change nothing in the profile. They run in the background at start, when the window opens, after a
reload and when a turn ends. While there is a finding, the sidebar shows `✗ 2 findings` (or `! 1 finding`) under the session's name
in the worst state's colour, and the header (and the details panel's upper band) shows `✗ 2` before the details hint; Enter on the
sidebar line, or a click on the badge, opens the window. With nothing found the sidebar says `✓ profile healthy` and the header
shows nothing. Findings are not remembered between sessions.

## The agent knows it runs in creampi

Every session creampi starts has a short note in the agent's system prompt (about 400 characters, the same for the whole
session) that says it runs in creampi, that you see creampi's screen and keys rather than Pi's, and that a skill named
`creampi` says how to do things the creampi way. The skill is listed in the Skills tab like any other. It tells the agent that
it cannot press creampi's keys, so it tells you which key or command to use (it knows `/context`, `/health`, `/problems`, `/memory`, `/diff` and its review keys, opening a file or link from the chat, and the details panel); how creampi, Pi, packages and skills are updated
(`/update`, then `/reload`; `/update pi` for Pi); how to add one of the optional extensions (`creampi extensions install NAME
--profile NAME`, showing you the `--dry-run` first); where skills go and how they are switched off; to ask for a credential
with the secret field and never in the chat; and how to report a bug.

Ask for what you want in plain words: "update my packages", "add the memory extension to this profile", "this looks like a
bug in creampi, report it". For a bug the agent first decides whose problem it is (when plain `pi` shows it too it is Pi's),
runs `creampi doctor --report` for the facts, looks for an existing issue when `gh` is signed in, **shows you the whole
draft**, and files it only after you say yes (with `gh`, or by giving you a link that opens the issue with the draft filled in).
It leaves out credentials, environment values and session contents. If the debug log would help, it asks you to run
`creampi doctor --report --log` yourself and paste what you are happy to share: it never reads the log.

The skill is written for the build that runs (its version, the issue tracker and the optional extensions) into
`~/.local/share/creampi/skills/<version>/creampi/SKILL.md` at each start. In the Skills tab, `o` switches it off for this
session, and the note goes with it; Pi's settings do not govern a skill an extension supplies, so `u` and `p` say so instead of
writing a setting. To turn both off for good, set Settings › Appearance › *Agent guide* (`agentGuide` in the config file); it
applies the next time creampi starts a session. Plain `pi` never gets either.

`creampi doctor --report [--profile NAME]` prints the block a bug report needs: creampi's version and commit, Pi's version, the
operating system, the terminal (`TERM`, `TERM_PROGRAM`, `COLORTERM`, and tmux's version when it can say), what `doctor` finds for
the profile and which optional extensions it has. It starts nothing. With `--log` it adds the last 40 lines of creampi's debug
log. Each secret's value is replaced by its name and your home folder by `~`, but read the block before you share it.

## Annotating a turn's Langfuse trace

With the `langfuse` extension (`@langfuse/pi-observability-plugin`) and its keys set up, `ga` in the chat opens the annotate window for
the turn the cursor is in, and `/annotate` (or **Annotate trace** in the commands dialog) for the last turn. It finds the turn's trace
among the session's traces, by the turn's number and its time, and shows the trace's short id, its time and whether it was matched by
the number or only by time (a branched session counts differently), above the prompt's first line. Then:

- **Score.** One row for each of the project's own score configs (not the archived ones), with its type: a number within its range,
  one of its categories (from a list), yes or no, or text. A value that does not fit is refused before anything is sent. A comment can
  go with the score. With no configs the window offers one yes-or-no score, `user_feedback`.
- **Saving again replaces your own score.** The score's id is made from the trace, the config and *you*: `trace.annotator` in
  creampi's config, which the first save makes from your login name and four random hex digits (`ubuntu-3f9a`) and shows in the
  message. A colleague's score for the same config stays; two people with the same login name on different machines do not replace each
  other.
- **Comment, queue, open.** Add a comment to the trace; add the trace to one of the project's annotation queues; `o` opens the trace's
  page the way links open elsewhere (`open.urls`). `r` looks again, for a trace that has not reached the server yet.
- **Scores the trace already has** are listed with where each came from and when, and a turn you looked up or scored carries `✎` and the
  number of its scores on the line that closes it.

Settings are read in the order the plugin reads them: `LANGFUSE_PUBLIC_KEY`, `LANGFUSE_SECRET_KEY` and `LANGFUSE_BASE_URL` (or
`LANGFUSE_HOST`) from creampi's environment and the profile's secrets, else `langfuse.json` in the profile's agent folder
(`publicKey`, `secretKey`, `baseUrl`). The address must be https, or http on this machine. creampi contacts the server **only** when
you open the window, look again or save: not when a session opens, not in the background. A request times out after 10 seconds,
follows no redirect, and the keys go nowhere but that server and are hidden from creampi's debug log. A failed save says what the server
said and leaves what you typed in the field.

## Skills across profiles, copies, groups and updates

The Skills tab (`/skills`; Settings → Skills) does more than switch one skill in the profile you run:

- **Other profiles.** With more than one Pi profile found when creampi started, the details of a skill list it in each:
  `profiles: default on · pi-b off · pi-c on` (*not found there* when that profile does not find it, *unreadable* when its
  `settings.json` is not valid JSON). **`P`** turns the skill on or off in another profile. That writes only that profile's
  user `settings.json`, through the same planner and writer, after a prompt that names the file and says a profile running
  elsewhere uses the change after its next reload. Looking at this runs no launcher script: the profiles are the ones found
  when creampi started, and only their settings files are read. With one profile none of this is shown.
- **Copy.** **`C`** copies the skill's folder to another profile's skills folder, to the project's `.pi/skills/` (the prompt
  says a copy there becomes part of the repository) or to `~/.agents/skills`, which every profile shares. It shows the source and
  the destination first, refuses when the destination already has a skill of that name, does not copy a link inside the skill
  that leads outside its folder, and leaves the source alone.
- **Groups.** **`m`** turns every skill under the highlighted skill's heading (a package, say) on or off at the chosen scope
  (`s` switches user and project), and with a search typed, **`M`** does the same for every skill the search shows. The prompt
  says how many skills will change before anything is saved. (`a` stays *Apply*, as the footer after a save says.)
- **Where it is updated from.** The details say `updated from:` a package (with `1.2.0 → 1.3.0` when the registry has a newer
  one), a git checkout the skill sits in (a clone you put under a skills folder; a repository around the whole skills folder does
  not count), or *not tracked*. **`U`** updates a package skill's package as the Packages tab does, and a checkout skill with
  `git pull --ff-only` after a confirmation that shows the command. Nothing can ask for a password: a server that wants one
  makes the command fail with git's message. `u` still means the user scope.

## Diff viewer

`/diff`, **Diff viewer** in the commands dialog (`ctrl+p`), or a click on the diff counts opens a full-screen,
read-only viewer over the chat. The mode line shows `DIFF`. It never stages, reverts, commits or writes anything, and
git runs in the background, so keys work while it says *loading…*.

```text
 Diff  All  Committed  Uncommitted  Last turn                              3 files +120 −8
▸ internal/app/a.go    +90 −4│internal/app/a.go  +90 −4
  b.go                 +30 −4│ 12 func A() {                      │ 12 func A() {
  new.txt               +0 −0│ 13   old()                         │ 13   new()
```

| Scope | Shows |
|---|---|
| **All** | The branch's commits since it left the default branch, plus everything uncommitted |
| **Committed** | Only the branch's commits |
| **Uncommitted** | Staged, unstaged and untracked (not ignored) changes |
| **Last turn** | What the agent's last turn edited or wrote, as its tools reported it. Works outside a repository |

The default branch is the remote's (`origin/HEAD`) when known, else `main`, else `master`. On that branch All and
Committed compare with `HEAD`. Outside a git repository only Last turn shows changes, and the other tabs say
"not a git repository".

| Key | Does |
|---|---|
| `h` `l` / `tab` `shift+tab` | Previous or next scope (or click a tab) |
| `J` `K` | Next or previous file (or click one in the list) |
| `j` `k` / arrows, `ctrl+d` `ctrl+u`, `g` `G` | Move the cursor a line, half a page, to the top or bottom. The view follows it, keeping three lines around it (the wheel scrolls; a click puts the cursor on a line) |
| `pgdn` `pgup` / `space` | A page |
| `]` `[` | Cursor to the first line of the next or previous hunk; `]` after the last hunk goes on to the next file |
| `/` then text, `n` `N` | Search the selected file (lower case ignores case, a capital matches exactly); every match is marked, `n` and `N` step through them and wrap round. `esc` clears the search, a second `esc` closes |
| `W` | Highlight the words that changed inside a changed line, on or off (on by default; the chat's edit rows show them too) |
| `w` | Wrap long lines instead of cutting them with `…` |
| `m` `M` | Mark the file reviewed and go to the next one that is not; show only the files not yet reviewed |
| `a` `A` `d` | Write a note on the line under the cursor, or on the whole file; delete the note under the cursor |
| `v` | Side by side or one column. Side by side needs a diff pane of 100 columns; where it does not fit, a message says why |
| `t` | Hide or show the file list. It shows by default from a 100-column terminal |
| `r` | Read the scope again |
| `esc` `q` `ctrl+c` | Close, back to where the keys were (to the prompt when there are notes) |
| `Q` | Close and drop the notes, after asking |

**Reviewing.** Mark a file with `m` and it shows `✓` in the list; the title counts them (`12/34 reviewed`). A mark
lasts until the file's diff changes, for instance when the agent edits it again, and is not saved. Notes are for the
agent: write them as you read, and when you close the viewer they are put in the prompt as a draft, each naming
its place the way the agent can open it, ready for you to edit and send. Nothing is sent for you. For example:

```text
Notes on the changes (Uncommitted):
- @internal/images/images.go:42 — try the text first?
- @internal/images/images.go (removed line 40: `return nil, nil`) — why was this dropped?
- @docs/usage.md — say that Super+V works now
```

A note belongs to the scope it was written in, because line numbers differ between scopes: in the other scopes it is
drawn at the top of its file, marked with the scope it was written in. The viewer still writes nothing to your files
or to git.

Lines carry old and new numbers and are coloured by file type. Colouring works line by line, so a string or comment
that spans lines can be coloured wrongly, and a very long diff is shown without it. A binary or too large file says so
instead of showing lines. Where the file list is shown, long paths keep their last part.

## Session titles

A session is listed by its name, so creampi names every new session. When you send the **first prompt** of a session
the name appears at once (the prompt, cleaned and cut to a short title), and a few seconds later a model's better title
replaces it, for example "Fix model picker wrong provider". After every **compaction** the session is titled again from
the summary Pi wrote, so the name follows what the session became. A title is at most 40 columns and about six words, so
it shows in full in the session browser.

A name you typed (`/name`, or the session browser's rename) is never replaced: creampi only renames a session whose name is
empty or is the last one creampi gave it (it remembers that in `~/.local/state/creampi/session-titles.json`). The model
that writes the titles is the session's own; the one-line call has no tools and saves no session. It is asked through
the running Pi, so a provider or sign-in that one of your extensions adds works for titles too; only when creampi's
companion extension is not connected does a separate Pi without extensions write them. Sessions you already have are
not renamed until their next compaction. Turn it off, or pick a cheaper model, with `sessionTitles` in the
[configuration](configuration.md).

## Side questions

`/btw <question>` (or `alt+b`) asks about the current work without adding anything to the conversation, also while
the agent is running. The answer comes from the session's model, through the running Pi, so the providers and sign-ins
your extensions add work here too. It has Pi's own read-only tools (`read`, `grep`, `find`, `ls`) and nothing that writes
or runs commands; like the agent's tools, they are refused on creampi's secrets folder, and secret values are hidden in
what they return. Follow-up questions keep the earlier questions and answers of that dialog, which live only in memory.
When creampi's companion extension is not connected, a separate Pi without extensions answers instead, and the dialog says
so: a model from an extension's provider is then not available there.

## Signing in and out

`/login` (or *Sign in* in the commands dialog) opens a window that lists Pi's providers in two groups: **Subscriptions**
(sign in with the browser) and **API keys**, each with whether you are signed in and how (*subscription*, *stored key*,
or the environment variable that supplies it). `/login <provider>` goes straight to one (`/login openrouter`). The mode
line shows `LOGIN`.

- **A subscription** runs Pi's own sign-in. creampi shows the address Pi gives, **opens it in your browser only when it
  is an `https://` address** (a plain `http://` or any other address is shown but never opened), and always lets you copy
  it with `c`. A device code is shown large, and `x` copies it. When Pi asks you to paste a code, or to choose between
  options, a field or list appears in the window. Pi shows the link and asks for the code at the same moment, so while
  the code field is still empty `c` and `x` copy the link and the code instead of typing (paste the code, or type
  anything else, and every key is text again); `ctrl+y` copies the link even then. Progress messages show as they arrive.
- **An API key** is typed into a masked field. creampi hands it to Pi to store; it never shows, logs or writes the key.
- **A provider that offers both** asks which you want first.
- **When it works** the window closes with a toast naming the provider and how many of its models are now in `ctrl+l`.
  There is no restart: Pi's session keeps running and its model list updates in place.
- `esc` cancels a flow (Pi stops waiting and nothing is saved) and shows the list again. A failure shows Pi's reason in
  the window; `enter` tries again.

`/logout` lists the providers you are signed in to, asks for confirmation, and has Pi remove the stored sign-in. A
sign-in that comes from an environment variable cannot be removed here (the window names the variable).

This needs creampi's companion extension and a Pi that offers sign-in to extensions. If either is missing, `/login`
says why, mentions that an old installed copy of the extension is refreshed with `creampi install`, and offers to hand
the terminal to plain `pi` as before (only while Pi is idle), then restarts Pi on the same session.

## Usage limits

`/usage` (or *Usage* in the commands dialog) shows how much of each limit you have used and when it resets. The mode
line shows `USAGE`. It lists every provider you are signed in to that creampi can read:

| Provider | Shows |
|---|---|
| Claude | the 5-hour and weekly windows, plus Sonnet and Opus weekly windows when your plan has them |
| ChatGPT / Codex | the 5-hour and weekly windows, and the plan |
| xAI | the credit period (weekly), and the products using it |
| OpenCode Go | the 5-hour, weekly and monthly windows |
| OpenRouter | the key's usage against its limit, what is left and when it resets, and the account's credits when the key may read them |
| GitHub Copilot | "usage not available here" and the address of its settings page |

Each limit is a bar with the percentage used and "resets in 2h 10m". Every provider loads on its own: the others show
as soon as they answer, a slow one says *loading…*, and keys keep working. A provider that fails says why on its own
entry (*sign-in expired: /login*, *could not read usage*, *timed out*) and the others are unaffected; if an older
reading is kept, it stays on screen with *refresh failed*. Results are kept for the session: reopening the window
shows them at once with their age, and anything older than a minute is refreshed in the background. `r` refreshes
everything now, `j`/`k` scroll, `esc` closes.

**Privacy.** creampi asks Pi for each credential with `pi auth` (the same binary and profile as the running Pi) and
never reads `auth.json` itself. A credential is held in memory for one request and sent only over HTTPS to the service
that issued it (Anthropic, ChatGPT, OpenRouter, xAI, OpenCode); a redirect to any other host is refused. It is never
written to the log, the screen, the clipboard or a file; the debug log records which providers were asked and how long
each took. The Claude, ChatGPT, xAI and OpenCode Go usage endpoints are not documented by their services and may change;
creampi reads them defensively and shows *could not read usage* if they do.

## Prompt history

`ctrl+r` in the prompt (or `/history`, or *Prompt history* in the commands dialog) lists what you typed before:
this session's prompts, newest first, then the prompts of the other sessions in this folder. A prompt typed several
times is listed once.

- Typing searches at once, as `ctrl+r` does in a shell. Every word you type must be in the prompt, in any order.
  What was already in the prompt is the first search.
- `up` / `down` move; `ctrl+r` again goes to the next match. The side pane shows the highlighted prompt whole.
- `enter` puts the prompt back in the prompt box, to edit or send. Nothing is sent for you.
- `esc` closes the window and leaves your prompt as it was.

The prompts are read from Pi's own session files when the window opens (the forty newest sessions of the folder);
creampi keeps no history file of its own. After Pi has crashed or the session was changed outside creampi, `ctrl+r`
restarts or re-opens the session instead, as before.

## Commands

`ctrl+p` lists every creampi command. Several can also be typed as `/name`: `/settings`, `/diff`, `/usage`, `/update`, `/login [provider]`, `/logout`, `/model`, `/compact`,
`/agents`, `/skills`, `/extensions`, `/mcp`, `/tools`, `/memory`, `/hotkeys`, `/reload`, `/scoped-models`, `/spawn`,
`/attach`, `/btw`, `/import <path>`, `/changelog`, `/secrets`, `/history`, and the session and model commands `/sessions` (or `/resume`), `/new`,
`/fork`, `/clone`, `/tree`, `/name [text]`, `/session`, `/export`, `/copy`, `/thinking` and `/compact [text]`. Pi's own commands, skills and prompt templates complete after `/`
too, and creampi shows argument hints where Pi provides them. A few Pi commands (`/share`, `/bug`) need plain Pi and
say so.

## Secrets: credentials for the agent, per profile

An agent often needs a credential (a Railway token for a development profile, a Replicate token for a content profile).
Instead of pasting it into the chat (where it reaches the model and the session file) or writing it into a file by hand,
give it to creampi. Each Pi profile has its own secrets file, so the profiles keep separate credentials.

- **The agent asks.** When it needs a credential it does not have, it calls the `request_secret` tool with the variable's name
  and why. The prompt box turns into a **masked field** (`•` for each character) with the name, the agent's reason as a
  quotation and creampi's own line "every command the agent runs will see this value"; the mode block reads `SECRET`.
  `Enter` saves, `Esc` declines. The agent is told `set`, `exists`, `declined`, `busy`, `timeout` (nobody answered within 10 minutes: it should ask again
  when you are back) or `unavailable` (creampi could not ask), never the value, and
  its next command has the variable. `Esc` here never aborts the running turn, and every key is typed into the field (a `/`
  does not open the commands dialog).
- **It will not take the keyboard from you.** The field opens at once only when the prompt is empty and you have not typed
  for a second. Otherwise (or while a dialog, pop-up or the diff view is open) a notice says which variable is wanted and
  **`alt+s`** opens the field when you are ready. A paste with a line break in the middle is refused; a trailing newline is
  dropped.
- **You add one yourself:** `/secrets` lists the profile's variable names (never values); `n` asks for a name and then opens
  the masked field.
- **Open the file:** "Secrets: open file" in the commands dialog (or `e` in `/secrets`). In **tmux** a pane opens to the
  right of creampi's, focused, with the file in your editor (Pi's `externalEditor`, else `$VISUAL`, else `$EDITOR`, else
  `nvim`, `vim` or `vi`); outside tmux the terminal goes to the editor and comes back when you quit it (`:qa`). What you
  save is applied: creampi checks the file every two seconds while its pane is open, and when the editor exits. For `nvim`,
  `vim` and `vi` creampi adds `-n -i NONE` so no swap, undo or viminfo copy of the secrets is left behind.
- **Where it is:** `~/.local/state/creampi/secrets/<profile key>.env` (folder `700`, file `600`), plain `KEY=value` lines
  with `#` comments. The key is `default` for `~/.pi/agent` and otherwise the profile's name plus a short hash of its folder.
  A line that cannot be used is skipped with a warning that names the line number. Names that change which programs run
  (`PATH`, `LD_*`, `NODE_OPTIONS`, `PROMPT_COMMAND`, `GIT_ASKPASS`, `PI_*`, `CREAMPI_*`, proxies, certificate paths and the like; the
  full list is in `internal/secrets/names.go`) are refused, in the file too.
- **Who sees the variables:** Pi's `bash` tool and your `!` commands, MCP servers started afterwards, subagents, and creampi's
  shell sessions. A secret added or removed during a session is applied to the running Pi at once; creampi also starts every
  new or restarted Pi with the current set. Deleting a variable that shadowed one of your own gives yours back.

**What hiding the values does and does not do.** Values of variables whose names contain `TOKEN`, `KEY`, `SECRET`, `PASSWORD`,
`PASSWD`, `CREDENTIAL`, `AUTH` or `PRIVATE` (8 or more characters) are replaced by `‹NAME›` before they reach the model, in
tool results, and in what creampi shows, logs and reports. This keeps accidents (`env`, a verbose CLI, an error message)
out of the conversation. This includes what is sent to the model that writes a compaction or branch summary, and your own
`!command` output. It is **not a security boundary**: a model can re-encode a value (base64, URL-encoding) and a variable whose
name does not match is not hidden. Not covered: a subagent's own session files, a user's own `!command` output as stored in
the session file (the model never sees it), the file Pi writes for a truncated `bash` output (`/tmp/pi-bash-*.log`, which
holds the output as the command printed it), the `/btw` side question when creampi's companion extension is not connected
(the separate Pi then has no secrets in its environment but can read files, including the secrets file), and the plain-text
secrets file itself (anyone who can read your home folder can read it). The
agent's file tools and `bash` are refused on the secrets folder, best effort (a command can build a path from pieces). The
agent's limits (8 requests, two refusals) are per session. Use narrowly scoped, short-lived credentials where you can.

## Shell sessions

The model can start other programs, including coding agents, in managed shell sessions. They appear in the sidebar's
*Shells* group. `ctrl+o` attaches one full screen (all keys go to the program), and `T` on an entry takes it over
completely. `x` on an entry ends it.

## When Pi crashes

The status line says `Pi exited — ctrl+r restarts it on this session`, and the chat shows the exit status and the last
lines Pi printed. `ctrl+r` restarts Pi on the same session and reloads its history. Details, including what happens when
the session's folder has been deleted, are in [Getting started](getting-started.md#troubleshooting). The full crash
report is in `~/.local/state/creampi/debug.log`.

## Notifications

When the terminal is unfocused, a finished turn, a subagent that needs attention, **a subagent that failed** and **a secret
the agent asks for** raise a desktop notification. A turn that ended on a model error says "creampi: stopped on an error"
with the category instead of "creampi: done". Settings → Appearance can turn them off.

**The terminal's own progress indicator** says the same on the tab or the taskbar entry: a moving bar while a turn,
a compaction or a background subagent is going, the paused state while a subagent or a secret request waits for you,
and the error state after Pi has exited. Ghostty, WezTerm, Windows Terminal and ConEmu draw it, and there it is on
unless you turn it off (Settings → Appearance → *Terminal progress*, or `terminalProgress` in the config file).
Elsewhere it is off unless you turn it on: tmux and screen do not pass it to the terminal, and a terminal that does
not know the sequence may show a notification instead. creampi writes the state again every five seconds, because
Ghostty takes an indicator away about fifteen seconds after it last heard of it.
