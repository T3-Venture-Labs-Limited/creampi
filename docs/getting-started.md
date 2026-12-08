# Getting started

## What you need

- **Linux or macOS.** Windows is not supported.
- **Pi 1.4 or newer** on your `PATH` (`pi --version`). Install it from [pi.dev](https://pi.dev); creampi is a front end
  for it and does not bundle it.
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

`creampi install` copies the binary to `~/.local/bin/creampi` and the companion extension to
`~/.local/share/creampi/`. It changes nothing else: not Pi's settings, not its profiles, not its sessions. Make sure
`~/.local/bin` is on your `PATH`.

To build by hand: `mise exec -- make build && bin/creampi install`.

To update, pull, run `./scripts/install.sh` again, and restart creampi. A running creampi keeps using the old binary
until you quit it.

To remove creampi, delete `~/.local/bin/creampi`, `~/.local/share/creampi/`, creampi's config folder
(`~/.config/creampi/`) and its state folder (see [Configuration](configuration.md#files-creampi-writes)).

## Check your setup

```sh
creampi doctor
```

`doctor` is a static check. It does not start Pi. It reports `ok`, `warn` or `fail` for Pi, your profile, the
settings file, the companion extension, the terminal, tmux, and the helper tools for your system (`wl-copy`,
`wl-paste`, `xclip`, `notify-send`, `xdg-open` and `git` on Linux; `pbcopy`, `osascript`, `open` and `git` on macOS). A
`warn` for `xclip` is harmless when `wl-copy` is present. It ends with the optional extensions your profile has and
how to add the ones it lacks (a missing one is never a problem). `creampi doctor --profile NAME` checks another
profile. `creampi doctor --report` prints the same facts as one block for a bug report (see
[the usage guide](usage.md#the-agent-knows-it-runs-in-creampi)).

## First run

```sh
creampi
```

You land on the start screen. Type a prompt and press `enter`. `tab` moves between the prompt and the chat,
`ctrl+p` opens the commands, and `F1` shows every key. See the [usage guide](usage.md).

Useful ways to start:

| Command | Effect |
|---------|--------|
| `creampi` | New session in the current folder (a profile list first, if you have several) |
| `creampi -c` | Continue the most recent session in this folder |
| `creampi -r` | Pick a session to resume |
| `creampi --session <id or path>` | Open one session |
| `creampi --model provider/id:thinking` | Start with a model |
| `creampi --name "my session"` | Give the session a name |
| `creampi -- <pi args>` | Pass the rest straight to Pi |

## Profiles

With one Pi profile, `~/.pi/agent`, there is nothing to set up: creampi uses it. If you use several, creampi finds them
and lets you choose (the choice screen shows the creampi logo):

- the default profile (`~/.pi/agent`);
- every executable on your `PATH` named `pi-*` that is a launcher script setting `PI_CODING_AGENT_DIR` and starting
  `pi` by name (in any way: `exec pi "$@"`, `pi "$@"`, `command pi`), listed under the script's name;
- every folder under `~/.pi/profiles/`;
- every profile named in the `profiles` object of [`config.json`](configuration.md#profiles).

```sh
creampi profiles             # list them, with the environment and folder each one sets
creampi --profile work       # start one (name, with or without the pi- prefix, any case, or its agent folder's name)
creampi --here --profile work   # start it in the current folder, not its usual one
```

If you switch Pi setups some other way (a shell alias such as `alias piw='PI_CODING_AGENT_DIR=~/work-pi pi'`, a script
with another name, a folder somewhere else), add it once and it is listed like the others:

```sh
creampi profiles add work --agent-dir ~/work-pi
creampi profiles add client --launcher ~/bin/client-pi
```

creampi never runs your real `pi` to learn a launcher's environment. It runs the launcher against a stand-in that
records the environment and exits, so what it applies is what the launcher would have given Pi. With one profile,
or when `PI_CODING_AGENT_DIR` is already set, no list is shown and nothing is probed.

You do not need launcher scripts. A folder under `~/.pi/profiles/<name>` is a profile, and so is anything in the
`profiles` object of [`config.json`](configuration.md#profiles). A launcher script is for a profile that also needs
other environment variables or a starting folder; here is the smallest useful one, saved as `pi-work` somewhere on
your `PATH` and made executable:

```sh
#!/usr/bin/env bash
export PI_CODING_AGENT_DIR="$HOME/.pi/profiles/work"
exec pi "$@"
```

A launcher stays in the folder you start it from, unless its own script changes directory.

## Optional extensions

creampi works without any other Pi extension, but a few add features to it: the subagent fleet window, diagnostics in
the sidebar, a Memory window and a live-session guard. `creampi extensions` shows what each of your profiles has and
`creampi extensions install NAME --profile PROFILE` adds one to a single profile, safely. See
[Optional extensions](extensions.md).

## Try it without touching your real profile

```sh
mise exec -- make build
scripts/live-env.sh run
scripts/live-env.sh down      # stop the fake model afterwards
```

This starts creampi on a throwaway profile with a scripted fake model. Sessions, memory and settings are separate
from yours. Type `MD` to stream a Markdown reply, `SLOW` for a six-second reply, or `CALL bash {"command":"ls"}` to
make the model call a tool.

## Troubleshooting

**`pi not found on PATH`.** Install Pi, or fix `PATH` for the shell that starts creampi.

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
