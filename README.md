<p align="center">
  <img src="docs/images/hero.png" alt="creampi's banner: the logo, a pi of blocks with a cream bar dripping over pink and teal legs, the name creampi and the line 'A terminal front end for the Pi coding agent', beside a creampi window showing an edit as a diff and a Markdown answer" width="100%">
</p>

<p align="center">
  <b>A terminal front end for the <a href="https://github.com/earendil-works/pi">Pi</a> coding agent:</b><br>
  a readable chat, live subagents, real panels, and a mouse that works.
</p>

<p align="center">
  <a href="#see-it-in-action">See it in action</a> ·
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#optional-extensions">Optional extensions</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#documentation">Documentation</a>
</p>

<p align="center">
  <a href="https://github.com/T3-Venture-Labs-Limited/creampi/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/T3-Venture-Labs-Limited/creampi/actions/workflows/ci.yml/badge.svg"></a>
  <img alt="Platforms: Linux and macOS" src="https://img.shields.io/badge/platform-linux%20%7C%20macOS-F7A1BE?style=flat-square&labelColor=16161E">
  <img alt="Needs Pi 1.4 or newer" src="https://img.shields.io/badge/pi-1.4%2B-65C4C8?style=flat-square&labelColor=16161E">
  <img alt="Go 1.27" src="https://img.shields.io/badge/go-1.27-FFE3C4?style=flat-square&labelColor=16161E">
  <img alt="Version 0.1.0-dev" src="https://img.shields.io/badge/version-0.1.0--dev-FFF5EA?style=flat-square&labelColor=16161E">
  <a href="LICENSE"><img alt="Licence: MIT" src="https://img.shields.io/badge/licence-MIT-65C4C8?style=flat-square&labelColor=16161E"></a>
</p>

---

creampi is written in Go with [Bubble Tea](https://github.com/charmbracelet/bubbletea). **Pi stays the engine**: the
agent loop, models, tools, sessions and extensions are all Pi's. creampi runs Pi as a child process in RPC mode
(`pi --mode rpc`) and owns only what you see and touch: the chat, the prompt, the panels, the dialogs and the mouse.
Your Pi settings, profiles and sessions are used as they are, and plain `pi` keeps working exactly as before.

Why: Pi draws its own screen with extensions, and under RPC most extension UI disappears. creampi rebuilds the parts
that matter for a daily workflow as native panels, so they keep working, can be clicked, and never stall behind a slow
extension.

## See it in action

<sub>Recorded with <code>scripts/readme-media.sh</code> on a throwaway Pi profile, with a scripted fake model
(<code>fake-1</code>) and a small demo project, so every run looks the same. Your own models and sessions take their
place when you use it.</sub>

### A chat you can read

Tool calls, thinking and the final answer look different. A finished turn folds its tool rows into one summary line,
so a long session reads as prompts and answers; click the line to open the turn again.

<p align="center"><img src="docs/images/turn.gif" alt="A prompt is typed, the model thinks, runs grep through bash and reads two files, streams a Markdown answer with a table and a code block, and the finished turn folds its three tools into one line" width="100%"></p>

### Everything on one screen

The chat renders diffs, Markdown tables and code. The sidebar shows the session's name, the files that changed and
the skills that are on; the mode line shows the folder, the branch with its diff counts, the model and the context use.

<p align="center"><img src="docs/images/creampi.png" alt="A full creampi window: a folded turn with a Markdown table, an edit shown as a coloured diff, an answer with a list, the sidebar with the logo, two changed files and one skill, and the mode line" width="100%"></p>

### Subagents you can watch

With [pi-subagents](docs/extensions.md), the children running in the background are listed above the prompt, one live
line each: what it is doing, how long it has run and what it has spent. A child that finishes stays a moment with its
last line.

<p align="center"><img src="docs/images/subagents.gif" alt="Three background subagents, parser, tests and docs, update live above the prompt as they read and search files; docs finishes and shows its one-line result" width="100%"></p>

`ctrl+f` opens the fleet: this session's runs and their children, with the selected child's transcript. From there you
can send it a message, interrupt it or stop it.

<p align="center"><img src="docs/images/fleet.png" alt="The subagent fleet window: a run with three children on the left, and on the right the parser child's transcript with the files it read" width="100%"></p>

### Panels instead of lost overlays

Settings (`F2`), the commands (`ctrl+p`), the session browser (`ctrl+s`) and the diff viewer (`/diff`) are native
windows you can click. OpenSpec changes, diagnostics, git worktrees, skills, packages, MCP servers and memory have
their own too. Settings apply together, to this session, this project or the whole profile.

<p align="center"><img src="docs/images/panel-settings.png" alt="The Settings window over the chat: appearance options such as tool density, folding finished turns, mouse and mode line glyphs, and the session's model" width="100%"></p>

<details>
<summary>The commands, the session browser and the diff viewer</summary>
<br>
<p align="center"><img src="docs/images/panel-commands.png" alt="The commands dialog: new session, resume, fork, OpenSpec changes, settings, worktrees, the diff viewer, the subagent fleet and more, with their keys" width="100%"></p>
<p align="center"><img src="docs/images/panel-sessions.png" alt="The session browser listing three sessions of this folder by their titles, with the current one marked and its first and latest prompts below" width="100%"></p>
<p align="center"><img src="docs/images/panel-diff.png" alt="The full-screen diff viewer: two changed files on the left and the coloured diff of config.go on the right" width="100%"></p>
</details>

### Prompt history

`ctrl+r` in the prompt lists what you typed in this session and in the folder's other sessions. Type to search, and
Enter puts the prompt back to edit or send.

<p align="center"><img src="docs/images/history.png" alt="The prompt history window with this session's two prompts and two prompts from other sessions in the same folder" width="100%"></p>

### Your colours

Fourteen terminal colour schemes are built in, and any Ghostty or Omarchy theme file in the themes folder works too.
creampi draws on your terminal's background, so each picture is a terminal set to that scheme.

<p align="center"><img src="docs/images/themes.png" alt="The same creampi window in six colour schemes: tokyonight, catppuccin-latte, gruvbox-dark, rose-pine, github-light and dracula" width="100%"></p>

### And more

- **The mouse works.** Wheel scrolling, clicks, and a plain drag that selects and copies chat text. Shift+drag still
  uses your terminal's own selection.
- **Vim-style keys where you want them.** `INSERT` in the prompt, `NORMAL` in the chat with a cursor, motions, `v`
  selection and `y` to copy.
- **Several Pi profiles.** Pick any of your Pi profiles from a list, or start one with `--profile`.
- **Safe to try.** A throwaway profile with a scripted fake model lets you look around without touching real sessions
  (see [Try it without risk](#try-it-without-risk)).

## Install

You need [Pi](https://pi.dev) 1.4 or newer on your `PATH` and a terminal with truecolor (Ghostty, kitty, WezTerm,
foot and Alacritty are tested). creampi runs on **Linux and macOS**.

```sh
git clone https://github.com/T3-Venture-Labs-Limited/creampi.git
cd creampi
./scripts/install.sh
```

The script builds creampi (it uses [mise](https://mise.jdx.dev) to get the Go version this repository pins, or a Go
1.27+ you already have), copies the binary to `~/.local/bin/creampi` and its companion extension to
`~/.local/share/creampi/`, and runs `creampi doctor`. It does not change Pi's settings, profiles or sessions. Make sure
`~/.local/bin` is on your `PATH`.

<details>
<summary>Without Go: a release binary, or building by hand</summary>

There is no tagged release yet. Once the first one is published, this downloads it for your OS and CPU (it needs the
`gh` CLI, signed in):

```sh
./scripts/install.sh --release
```

Until then, or to build by hand:

```sh
mise exec -- make build               # builds bin/creampi
bin/creampi install                   # copies it to ~/.local/bin and the extension to ~/.local/share/creampi
```

</details>

**Update:** `git pull && ./scripts/install.sh`, then restart creampi (a running creampi keeps the binary it started
from). **Remove:** delete `~/.local/bin/creampi`, `~/.local/share/creampi/`, and creampi's config and state folders
(see [Configuration](docs/configuration.md#files-creampi-writes)).

## Quick start

```sh
creampi doctor        # checks Pi, your profile, the terminal and helper tools; never starts Pi
creampi               # start (a profile list first, if you have several)
creampi -c            # continue the most recent session in this folder
creampi -r            # pick a session to resume
```

| Key | Does |
|---|---|
| `tab` | Moves between the prompt and the chat |
| `ctrl+p` | Opens the commands |
| `ctrl+/` | Shows the keys of the place you are in |
| `F2` | Opens settings |
| `ctrl+f` | Opens the subagent fleet |
| `ctrl+s` | Opens the session browser |

The [usage guide](docs/usage.md) has the rest.

## It uses your Pi setup

creampi reads Pi's own files and starts Pi with them, so it works with whatever you already have:

- **The default profile** (`~/.pi/agent`, or whatever `PI_CODING_AGENT_DIR` says) is used with no configuration.
- **More profiles are found for you**: launcher scripts named `pi-*` on your `PATH` that set `PI_CODING_AGENT_DIR`,
  folders under `~/.pi/profiles/`, and anything you list in creampi's config. `creampi profiles` shows what it found;
  `creampi --profile NAME` starts one. A setup it cannot find (a shell alias, a script with another name) is added
  once with `creampi profiles add NAME --agent-dir DIR` or `--launcher PATH`.
- **Your providers and sign-ins, everywhere.** Session titles and `/btw` side questions are answered by the running Pi,
  so a provider or sign-in that one of your extensions adds works there too. The model picker lists the providers you
  signed in to with `/login` first.
- **Nothing is written to Pi's settings** unless you ask for it in the Settings window or with
  `creampi extensions install` (below), and both show the change first.
- **Models, logins and MCP servers are Pi's.** Sign in with `/login` as usual.

## Optional extensions

creampi works with none of them. Each one switches on a feature that would otherwise have nothing to show:

| Extension | Adds | Package |
|---|---|---|
| `subagents` | Subagent fleet window, live subagent cards, the agents window | `pi-subagents` |
| `lens` | The sidebar's Diagnostics section and the lens reports window | `pi-lens` |
| `memory` | The Memory window (read-only) | `pi-memory` |
| `sessions` | A warning when plain Pi already has a session open | `@vanillagreen/pi-session-manager` |
| `langfuse` | Langfuse traces of each turn, to score, comment on and queue from the chat | `@langfuse/pi-observability-plugin` |
| `openspec` | The OpenSpec window, block and sidebar section | the `openspec` program |

```sh
creampi extensions                                   # what each of your profiles has
creampi extensions install subagents lens --dry-run  # see exactly what would happen
creampi extensions install subagents lens --profile work
```

Installing goes through Pi's own `pi install`, into **one profile only**, pinned to the version creampi is known to
work with. creampi keeps a backup of that profile's `settings.json`, and puts it back if anything other than the
`packages` list would change. Your other profiles are never touched. See [Optional extensions](docs/extensions.md).

## Platforms and terminals

| | Status |
|---|---|
| Linux (x86-64, arm64) | The author's daily driver |
| macOS (Apple silicon, Intel) | Built and tested in CI; copy uses `pbcopy`, notifications use the terminal or `osascript` |
| Windows | Not supported |

Image thumbnails need a terminal that speaks the kitty graphics protocol. In tmux, set `allow-passthrough on` for
thumbnails and notifications. If the mode line shows boxes, set *Mode line glyphs* to `plain` in Settings (the default
glyphs need a patched "Nerd" font). `creampi doctor` explains each of these for your machine.

## Configuration

Most things are on the Settings screen (`F2`). Everything it can change is also in
`~/.config/creampi/config.json`: theme, tool density, cursor, model picker order, session titles, worktree branch
names and extra profiles. See [Configuration](docs/configuration.md).

## Documentation

| Guide | What it covers |
|---|---|
| [Getting started](docs/getting-started.md) | Install, first run, profiles, troubleshooting |
| [Usage](docs/usage.md) | The screen, keys, mouse, subagents, panels |
| [Optional extensions](docs/extensions.md) | What each one adds and how to install it safely |
| [Configuration](docs/configuration.md) | `config.json`, settings, environment variables, files creampi writes |
| [Architecture](docs/architecture.md) | How creampi and Pi fit together |
| [Development](docs/development.md) | Build, test, the README's pictures, changelog and release rules |
| [Changelog](CHANGELOG.md) | What changed, newest first |

## Try it without risk

```sh
mise exec -- make build
scripts/live-env.sh run      # a throwaway profile and a scripted fake model
scripts/live-env.sh down     # stop the fake model afterwards
```

In the fake model type `MD` for a Markdown reply (add `THINK` for reasoning), `SLOW` for a slow one, or
`CALL bash {"command":"ls"}` to make it call a tool.

## Contributing

Read [CONTRIBUTING.md](CONTRIBUTING.md). In short: `mise exec -- make check` before you push, and one line in
[`CHANGELOG.md`](CHANGELOG.md) for every push (a git hook enforces it; `make hooks` installs it).

## Status and licence

creampi is at version `0.1.0-dev` and in daily use by its authors. Plain Pi stays the default; creampi is opt-in
through the `creampi` command.

creampi is released under the [MIT licence](LICENSE), copyright T3 Venture Labs Limited. Third-party libraries and
their licences are listed in [`THIRD_PARTY.md`](THIRD_PARTY.md). Crush was studied for design ideas only and none of
its code is used.
