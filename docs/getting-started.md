# Getting started

## What you need

- **Linux or macOS.** Windows is not supported.
- **Not Pi.** creampi brings the Pi it runs on. If you have Pi already, the two share sign-ins and sessions.
- **A network** for the first start, which downloads about 100 MB.
- **A terminal with truecolor.** Ghostty, kitty, foot, Alacritty and WezTerm are tested.
- To build from source: [mise](https://mise.jdx.dev) (it fetches the Go version this repository pins) or Go 1.27+.
  A release binary needs neither, but there is no tagged release yet.
- Optional: `git` (branch, diff counts and worktrees), `wl-copy` or `xclip` on Linux and `pbcopy` on macOS (the
  clipboard), `notify-send` on Linux and `osascript` on macOS (notification fallback), and the `openspec` program.

## Install

```sh
git clone https://github.com/T3-Venture-Labs-Limited/creampi.git
cd creampi
./scripts/install.sh
```

The script builds creampi, runs `creampi install`, and finishes with `creampi doctor`. It tries, in order: building
with mise, building with a Go 1.27+ on your `PATH`, and (with `--release`, or when there is no Go) downloading a release
binary with the `gh` CLI. `--source` and `--release` force one of them, and `--no-doctor` skips the check.

`creampi install` copies the binary to `~/.local/bin/creampi` and the companion extension to `~/.local/share/creampi/`, and
downloads creampi's Pi and extensions there. It changes nothing else: not the settings or sessions of a Pi you have. Make sure
`~/.local/bin` is on your `PATH`.

To build by hand: `mise exec -- make build && bin/creampi install`.

To update, pull, run `./scripts/install.sh` again, and restart creampi. That updates Pi and the extensions as well. A running
creampi keeps using what it started with until you quit it.

To remove creampi, delete `~/.local/bin/creampi`, `~/.local/share/creampi/`, creampi's config folder
(`~/.config/creampi/`) and its state folder (see [Configuration](configuration.md#files-creampi-writes)).

## Check your setup

```sh
creampi doctor
```

`doctor` is a static check. It does not start Pi. It reports `ok`, `warn` or `fail` for Pi, its folder, the
settings file, the companion extension, the terminal, tmux, and the helper tools for your system (`wl-copy`,
`wl-paste`, `xclip`, `notify-send`, `xdg-open` and `git` on Linux; `pbcopy`, `osascript`, `open` and `git` on macOS). A
`warn` for `xclip` is harmless when `wl-copy` is present. It ends with the extensions that are on
and off. `creampi doctor --report` prints the same facts as one block for a bug report (see
[the usage guide](usage.md#the-agent-knows-it-runs-in-creampi)).

## First run

```sh
creampi
```

The start screen opens at once, and Pi starts behind it. The first time it downloads Pi and the extensions, and says how far
it is. You can type meanwhile: `enter` sends the prompt as soon as Pi is ready (`esc` takes it back). `/login` signs in to a
model provider. `tab` moves between the prompt and the chat,
`ctrl+p` opens the commands, and `F1` shows every key. See the [usage guide](usage.md).

Useful ways to start:

| Command | Effect |
|---------|--------|
| `creampi` | New session in the current folder |
| `creampi -c` | Continue the most recent session in this folder |
| `creampi -r` | Pick a session to resume |
| `creampi --session <id or path>` | Open one session |
| `creampi --model provider/id:thinking` | Start with a model |
| `creampi --name "my session"` | Give the session a name |
| `creampi -- <pi args>` | Pass the rest straight to Pi |

## One setup

creampi has one setup, in Pi's usual folder `~/.pi/agent`: sign-ins, sessions, models, MCP servers and skills. Earlier
versions chose between several Pi profiles; that is gone. To start with another folder, set Pi's own variable:
`PI_CODING_AGENT_DIR=~/work-pi creampi`.

## Extensions

creampi comes with its extensions. `creampi extensions` lists them and switches them; see [Extensions](extensions.md).

## Try it without touching your real setup

```sh
mise exec -- make build
scripts/live-env.sh run
scripts/live-env.sh down      # stop the fake model afterwards
```

This starts creampi in a throwaway setup with a scripted fake model. Sessions, memory and settings are separate
from yours. Type `MD` to stream a Markdown reply, `SLOW` for a six-second reply, or `CALL bash {"command":"ls"}` to
make the model call a tool.

## Troubleshooting

**creampi could not download its Pi and extensions.** It needs `github.com` and `registry.npmjs.org`. Check the network and
start again; what was half done is started afresh. With a Pi of your own on `PATH`, creampi runs on that meanwhile.

**An extension of mine is missing.** creampi loads its own set, not the extensions of Pi's settings. Add yours with
`creampi extensions add PATH`, or see [Extensions](extensions.md#change-what-is-on).

**Copying does nothing.** Run `creampi doctor`. Without `wl-copy` or `xclip` (Linux) or `pbcopy` (macOS), creampi uses
the terminal clipboard escape (OSC 52). In tmux that needs `set -g set-clipboard on`. The toast says `copied (terminal clipboard)` when it
used the escape.

**Image thumbnails or notifications do not appear in tmux.** Set `set -g allow-passthrough on`. `doctor` reports
this.

**Escape feels slow in tmux.** tmux waits `escape-time` milliseconds after a bare Esc. Set `set -sg escape-time 10`.

**A plain drag does not select text.** You are probably running an old build. Rebuild, run `make install`, and
restart creampi. If it still does not, check `creampi` Appearance settings: the mouse switch must be on. With the
mouse off, your terminal selects text itself.

**Pi exited.** The status line says so. `ctrl+r` restarts Pi on the same session. If the session's folder no longer
exists (a deleted git worktree, say), Pi will not resume it there, so creampi restarts on a *copy* of the session in the
nearest folder that exists (for a path inside `.worktrees/`, the repository) and tells you where. The history comes
with it and the original session file is left alone. To find out why Pi died, read `~/.local/state/creampi/debug.log`:
every crash writes the exit status and Pi's last stderr lines there, including Bun's crash report.

**Something odd and you want timings.** Start with `CREAMPI_TIMING=1 creampi`. creampi then logs how long each UI
step and each key wait took to `~/.local/state/creampi/debug.log`.
