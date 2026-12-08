# Optional extensions

creampi works with a plain Pi. A few Pi extensions make it show more, and this page says which, what each one adds,
and how to put one into a profile without disturbing the rest of that profile.

## What there is

| Name | Adds | Without it | Package or program |
|---|---|---|---|
| `subagents` | The fleet window (`ctrl+f`), live subagent cards in the chat, the pinned block of running children and the agents window (`/agents`) | A subagent call is one plain tool row | `pi-subagents` |
| `lens` | The sidebar's Diagnostics section and the lens reports window | No diagnostics section | `pi-lens` |
| `memory` | The Memory window (long-term memory, scratchpad and daily logs, read-only) and a short wait for the exit summary when you quit | No Memory window | `pi-memory` |
| `sessions` | A warning when plain Pi, outside creampi, already has the session open | creampi cannot see a session that plain Pi has open | `@vanillagreen/pi-session-manager` |
| `langfuse` | A Langfuse trace for every turn, which creampi can score, comment on and queue from the chat (`ga`, `/annotate`) | Turns are not traced, so there is nothing to annotate | `@langfuse/pi-observability-plugin` |
| `openspec` | The OpenSpec window, the block above the prompt and the sidebar section | No OpenSpec panel | the `openspec` program |

`openspec` is a program on your `PATH`, not a Pi package. creampi names it and says how to install it
(`npm install -g @fission-ai/openspec`), but never installs it for you.

`pi-memory` has needs of its own: its search tool asks for the `qmd` program (it says how to install it when you first
start Pi with it). creampi's Memory window reads the memory files directly and does not need `qmd`.

Everything else in creampi (the chat, the prompt, sessions, settings, packages, MCP, skills, worktrees, side questions,
shell sessions and the usage view) needs nothing extra.

## See what you have

```sh
creampi extensions                 # a table: one column per profile
creampi extensions info subagents  # what it adds, and where it is
creampi doctor                     # the same, at the end of the environment check
```

```text
Optional extensions. creampi works without them; each one switches on a feature.

  EXTENSION  ADDS                 default      work
  subagents  Subagent fleet       yes 0.73.1   -
  lens       Diagnostics          -            -
  memory     Memory               yes 0.4.2    yes 0.4.2
  sessions   Live-session guard   -            -
  openspec   OpenSpec             yes          yes

Details:  creampi extensions info NAME
Install:  creampi extensions install subagents lens sessions --profile NAME
```

`yes` means installed (with its version), `-` means not there, and `listed, not installed` means the profile's settings
name the package but it is not on disk (run `pi update` for that profile, or remove the entry). A package that you
installed from a git URL or a local folder counts too, when its `package.json` has the right name.

## Install into one profile

```sh
creampi extensions install subagents lens --profile work
```

- **Which profile.** `--profile NAME` (the names from `creampi profiles`, with or without `pi-`). Without it, creampi
  uses the profile your shell is already in (`PI_CODING_AGENT_DIR`), or your only profile. If you have several and say
  nothing, it stops and asks, rather than guessing.
- **What runs.** Pi's own `pi install npm:<package>@<version>` for each package, with that profile's environment, from
  the profile's own agent folder. creampi does not edit the settings file itself.
- **Which version.** The one creampi is known to work with (`creampi extensions info NAME` shows it). `--latest`
  installs the newest instead. A pinned package is skipped by `pi update`; remove the `@version` from its entry in
  `settings.json` if you want it to float.
- **Ask first.** It prints the plan and asks `Install now? [y/N]`. `--dry-run` only prints it. `--yes` skips the
  question, which is what a script needs. Without a terminal and without `--yes` it refuses.
- **`all`.** `creampi extensions install all` means every Pi package in the table (not `openspec`).

### What it promises

Installing an extension must not change anything else in your profile, so it checks that.

1. Before anything runs, it copies the profile's `settings.json` to `settings.json.creampi-backup-<time>` beside it.
   A `settings.json` that is not valid JSON is never touched.
2. After each install it compares the file with the original. Every key other than `packages` must be the same, every
   package that was listed must still be listed, exactly as it was, and the only new entries must be the ones just
   installed.
3. If any of that is false, it puts the original file back (with its original permissions), says what moved, and
   stops. The backup stays where it is.
4. Only the chosen profile's agent folder is involved. Other profiles, your sessions and your project's `.pi/` are
   not read or written.

Pi itself still writes inside the profile's agent folder, as it does for any `pi install` (it unpacks the package under
`npm/`). To undo an install, remove the package the way you would for any Pi package: `pi remove <source>` with the
profile's `PI_CODING_AGENT_DIR`, or Settings → Packages in creampi.

After installing, restart creampi (or run `/reload` in a running session) to load the new package.

## Installing by hand

`creampi extensions` is a convenience over Pi's own commands, not a replacement. These do the same:

```sh
PI_CODING_AGENT_DIR=~/.pi/profiles/work pi install npm:pi-subagents@0.73.1
```

or open Settings (`F2`) → Packages in creampi and press `i`. Either way the package goes into the settings of the
profile you are in.

## Pi extensions whose screens creampi replaces

Some popular Pi extensions draw a footer, a status or an overlay that cannot show under creampi's RPC mode. creampi
draws its own for these, and hides the extension's, so you do not see a duplicate: `pi-notify`,
`pi-powerline-footer`, `pi-tool-display`, `@vanillagreen/pi-tool-renderer`, `pi-image-view`,
`@tian.zuo/pi-token-speed`, `pi-interactive-shell`, `@fradser/pi-btw`, Orca's `orca-*` extensions, and the OpenSpec
status widget. They still load in plain Pi, and creampi leaves them installed. You do not need them for creampi.

If you prefer an extension's own commands, status line or widgets, keep them: name it in `extensions.keepUI` in
[`config.json`](configuration.md), for example `{"extensions": {"keepUI": ["pi-powerline-footer"]}}`. `creampi doctor`
lists the replaced extensions your profile has, and Settings › Packages marks each one.

## creampi's own companion extension

creampi ships one small extension of its own, `creampi-bridge.ts`, embedded in the binary. It gives creampi a private
channel to Pi (for sign-in, the settings window, a few panels, and the session titles and `/btw` side questions, which
it answers with the running Pi's providers and sign-ins) and is loaded **only** when creampi starts Pi, with
`-e`; it is never added to your settings, so plain `pi` never shows a `creampi-*` command. `creampi install` copies it
to `~/.local/share/creampi/`, and `creampi doctor` says whether that copy matches the binary.

## For maintainers: adding an extension to the list

The list is `Catalog()` in `internal/addons/addons.go`. A new entry needs an ID, a title, what it adds and what happens
without it, and for a package the npm name and a version creampi has been checked against. Tests in
`internal/addons` check the list is well formed, and the contract tests in `internal/contracts` pin the names creampi
reads from `pi-lens` and `pi-subagents`.
