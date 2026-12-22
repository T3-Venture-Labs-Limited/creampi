# Changelog

All notable changes to creampi are recorded here, newest first. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

**Every push updates this file.** Add a line under `[Unreleased]` for what the push changes for a user or for a
developer. A git hook refuses a push that does not (`make hooks` installs it). See
[`docs/development.md`](docs/development.md#documentation-and-changelog).

## [Unreleased]

### Changed
- **creampi comes complete.** It brings the Pi it runs on (1.10.0) and its extensions: subagents, diagnostics, memory, the
  live-session guard, web and file search, and tracing when Langfuse keys are set; `claude`, `recall` and `ponytail` are there to
  switch on. The first start (or `creampi install`) downloads them, about 100 MB, checked against checksums creampi carries. You no longer
  need Pi first. `creampi extensions` lists them, `on`/`off` switches one, `add PATH` loads one of your own, and `use pi` goes back to the Pi
  on your `PATH` with the extensions of its settings.
- **Extensions installed in Pi no longer load in creampi** unless you add them (or `use pi`). Sign-ins, sessions, models, MCP servers and
  skills are still shared, and plain `pi` is not touched.
- **One setup instead of profiles.** The profile list at start, `--profile`, `--here`, `creampi profiles` and the `profiles` object of
  `config.json` are gone. `PI_CODING_AGENT_DIR` still points creampi at another Pi folder.
- **The window opens at once**, in about a tenth of a second, and Pi starts behind it. What you type meanwhile is kept, and `enter`
  sends it as soon as Pi is ready.
- `/update` and `/update pi` apply only with `creampi extensions use pi`; otherwise Pi and the extensions change with creampi.

### Added
- **Diffs of what shell commands change.** A command that changes files shows their diffs in its row (inside a git repository).
- **Files changed**: a finished turn shows every file it changed, with its diff, between the folded work and the answer.
- Syntax colours and tinted lines in the chat's diffs, coloured commands and command output, and a colour for each kind of tool.
- Settings for Pi's four notices (cache misses, cache warming, compaction costs, dropped reasoning), and no more rows for two settings Pi
  removed.

### Fixed
- **The token rate** was near 1 tok/s for Anthropic models, which report one token until a reply ends. It is now estimated from the
  text while a reply streams (marked `~`) and is the provider's count as soon as the reply ends.
- **Omarchy themes**: text and tool output had the same colour in most of them, and hints and line numbers could be almost invisible.
  The levels now differ and can be read in every theme.
- **Slow starts from pi-lens.** It looked on disk for every project it knew at each start, with Pi standing still, which took a second or
  two when one of them was on a network drive. creampi gives it a folder per project.
- **Subagents that run in the foreground** (`async: false`) failed with "Cannot find package '@earendil-works/pi-coding-agent'" on the
  standalone Pi program. They work with creampi's own set.
- A creampi that was built but not installed loaded the companion extension of the installed one. Each build now loads its own.
- A subagent call that failed no longer says it is waiting for the subagent.
- `/btw` answered by a separate Pi (when the companion extension is not connected) could read the secrets file. It is refused now.

### Added in the first release
- **The first public release of creampi** (0.1.0-dev), a terminal UI for the Pi coding agent. It was developed in
  private until now; this summary describes what it does today.
- **creampi is MIT licensed.** A `LICENSE` file (copyright T3 Venture Labs Limited) is in the repository and in every
  release archive; before this, no licence was given.

**Chat**

- A chat with streaming replies, thinking, images and tool rows for bash, read, grep, find, ls, edit and write (with
  diffs). A finished turn folds its work into one summary line, so it reads as prompt, work and answer.
- What the agent writes between tool calls is a dimmer *note*; `]` `[`, `)` `(` and `}` `{` jump between prompts,
  answers and notes, and `gO` (or `/outline`) opens an outline of the conversation.
- A text cursor and vim motions in the chat, `v`/`V` selection and yanks, a scrollbar, and mouse selection that copies
  only the text. Copying also sends OSC 52, so it reaches your own clipboard over SSH.
- `enter` opens the entry under the cursor in a window with search, a line filter, wrapping and raw text; `o` opens a
  file path in your editor at the line, or a link in the browser.
- A diff viewer (`/diff`) with scopes, side-by-side view, highlighted word changes, search, reviewed marks and line
  notes that become a draft in the prompt. It writes nothing to files or git.

**Prompt**

- A prompt editor with `@` file and `/` command completion, argument hints, image paste with `ctrl+v` and `alt+e` to
  write the prompt in `$EDITOR`.
- Prompt history: `ctrl+r` or `/history` searches what you typed in this session and the folder's other sessions.
- An nvim-style mode line (`INSERT`, `NORMAL`, `VISUAL`, ...) with the folder, the branch and its diff counts, the model,
  the reasoning level, the context use, the token rate and the session's cost. `ctrl+/` shows the keys of the place you
  are in.

**Subagents**

- Inline subagent rows that show each child's task, current tool, output, tokens and time, and say when the parent is
  waiting.
- A pinned block above the prompt with one live line per child, and a fleet window with each run's history and
  transcript. A child's session opens as an ordinary session.

**Windows and panels**

- A sidebar or a one-line header (`ctrl+b`) with the session's changes, diagnostics and skills; the layout adapts down
  to a 40×10 terminal.
- Session browser, worktree switcher, model picker (grouped by subscription, API key and fallback), commands dialog
  that searches commands, skills and prompts from any tab, and an OpenSpec block that shows a project's changes.
- `/context` shows what fills the model's context; `/problems` lists failed extensions and pi-lens diagnostics;
  `/health` lists what is broken or wasteful in the profile, each with how to fix it.
- `/notifications` keeps what Pi, extensions and creampi announce, with an unread count in the header; desktop
  notifications when the terminal is unfocused.
- `/btw` side questions that never touch the conversation, short session titles from the first prompt, and managed
  shell sessions the agent starts and you can attach to.
- `/usage` shows your subscription limits per provider; `/login` and `/logout` sign in without leaving creampi.

**Profiles and Pi settings**

- creampi finds your Pi profiles (the default, `pi-*` launcher scripts, folders under `~/.pi/profiles/` and entries in
  `config.json`), offers a list at start and applies a profile's environment and folder before Pi starts.
  `creampi profiles add` and `remove` handle the ones it cannot find.
- One Settings screen for every Pi setting, models, skills, packages, extensions, MCP servers and memory, with session,
  project and profile scopes and a single Apply step.
- The Skills tab lists every skill Pi loads, switches skills on and off per profile, copies them between profiles and
  updates them from their package or git checkout.
- Update notices for Pi and for extensions; `/update` updates extensions, and `/update pi` updates Pi only after you
  confirm.

**Optional extensions**

- `creampi extensions` lists, per profile, the optional extras creampi works with (the subagents, lens, memory,
  sessions and Langfuse tracing packages, and the OpenSpec CLI) and installs the packages into one profile through
  `pi install`, pinned, with a dry run, a confirmation, a settings backup and rollback.
- `ga` scores and comments a turn's Langfuse trace without leaving the chat, when the Langfuse plugin is installed.

**Secrets**

- A secrets file per profile whose variables are in the agent's environment. The agent asks for a missing one with
  `request_secret`, you type it into a masked field, and its value is hidden from the model and from what creampi shows
  and logs (best effort, as `docs/usage.md` explains).

**Themes and the terminal**

- Fourteen built-in theme packs, any Ghostty-format scheme or Omarchy `colors.toml` in `~/.config/creampi/themes/`, an
  optional Nerd Font icon set, and reduced motion.
- The terminal's own progress indicator (OSC 9;4) shows a running turn, a wait for you and a Pi that exited.

**Install and doctor**

- `scripts/install.sh` builds creampi (with mise or Go 1.27+) or downloads a release, installs it and runs
  `creampi doctor`. Builds for Linux and macOS on amd64 and arm64.
- `creampi doctor` checks the environment without starting Pi; `creampi doctor --report` prints what a bug report
  needs, and `--log` adds the end of the debug log with secret values and the home folder hidden.
- When Pi crashes, creampi keeps Pi's last stderr lines in `debug.log`, and `ctrl+r` restarts it on the same session
  (on a copy in the nearest folder that exists when the session's folder is gone).
- Every session creampi starts has a `creampi` skill that tells the agent how creampi works and how to draft a bug
  report with you.

**For developers**

- A hermetic test harness that runs a real Pi against a fake local model, golden tests for every screen, and CI on Linux
  and macOS.
- `scripts/try.sh` and `scripts/live-env.sh` run creampi on a throwaway profile with a fake model, and a pre-push hook
  requires a changelog entry.
- `scripts/readme-media.sh` makes the README's pictures and animations again from real runs on that throwaway profile:
  the fake model plays a scripted turn from a JSON file (`FAKE_LLM_SCRIPT`), and `scripts/ansi2html.py` draws a capture
  in a colour scheme's colours (`--scheme`) with the cursor (`--cursor`).
