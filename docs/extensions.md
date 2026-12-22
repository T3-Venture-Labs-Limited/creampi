# Extensions

creampi comes complete: it brings the Pi it runs on and a set of extensions that were tested together with it. There is
nothing to choose or install before you start.

## What it comes with

| Name | On | Adds | Package |
|---|---|---|---|
| `subagents` | yes | Agents that run beside yours: the fleet window (`ctrl+f`), live cards in the chat, the pinned block of running children and the agents window (`/agents`) | `pi-subagents` |
| `lens` | yes | Language-server and lint findings after every edit, for the agent and in the sidebar's Diagnostics | `pi-lens` |
| `memory` | yes | Notes the agent keeps between sessions, and the Memory window | `pi-memory` |
| `sessions` | yes | A warning when plain Pi, outside creampi, already has a session open | `@vanillagreen/pi-session-manager` |
| `web` | yes, needs a Parallel sign-in or key (`/login`) | Web search, page fetching and research with sources | `@parallel-web/pi-extension` |
| `files` | yes | Fast fuzzy search for files and text | `@ff-labs/pi-fff` |
| `tracing` | when Langfuse keys are set | A Langfuse trace for every turn, which you can score and comment on (`ga`, `/annotate`) | carried by creampi (`internal/pack/files/tracing`) |
| `claude` | no | Makes a Claude Pro or Max sign-in work reliably; API keys do not need it | `@gotgenes/pi-anthropic-auth` |
| `recall` | no | Lets the agent search and question your past sessions | `@ogulcancelik/pi-session-recall` |
| `ponytail` | no | A working style that prefers the smallest change that does the job | `@dietrichgebert/ponytail` |

`creampi extensions` prints this list for your setup. Two programs are not part of it: `openspec` (the OpenSpec window;
`npm install -g @fission-ai/openspec`) and `qmd`, which pi-memory's search asks for.

## Change what is on

```sh
creampi extensions on ponytail claude     # switch some on
creampi extensions off lens               # switch one off
creampi extensions add ~/my-extension.ts  # load one of your own as well: a file or a package folder
creampi extensions remove ~/my-extension.ts
```

The choice is kept in creampi's [`config.json`](configuration.md) and counts from the next start.

**Extensions you installed in Pi do not load in creampi.** That covers `pi install`, `~/.pi/agent/extensions/` and a
project's `.pi/extensions/`: they stay as they are and load in plain `pi`. Add the ones you want with
`creampi extensions add`. Skills, prompts and themes are different: those of your Pi settings and packages load in both.

**To use your own Pi instead**, with the extensions of its settings, as creampi did before it had its own:

```sh
creampi extensions use pi        # and `use creampi` to go back
```

creampi then hides the footers, statuses and overlays that some extensions draw and that it replaces: `pi-notify`,
`pi-powerline-footer`, `pi-tool-display`, `@vanillagreen/pi-tool-renderer`, `pi-image-view`, `@tian.zuo/pi-token-speed`,
`pi-interactive-shell`, `@fradser/pi-btw`, Orca's `orca-*` extensions and the OpenSpec status widget. Name one in
`extensions.keepUI` to keep its own.

## Where it comes from

The first start (or `creampi install`) downloads about 100 MB into `~/.local/share/creampi/`: Pi from its GitHub release and
the packages from the npm registry. creampi carries the exact versions and checksums; a download that does not match is
refused, and no package's install script runs. After that creampi starts without a network. If the download fails and you
have a Pi of your own, creampi runs on that one, says so, and tries again at the next start.

Your Pi folder (`~/.pi/agent`) stays the only place for sign-ins, sessions, models, MCP servers and skills, so plain `pi` and
creampi share them. creampi does not write to Pi's settings to load its extensions.

**Updates.** Pi and the extensions change when you update creampi, together and tested, never one by one. An older set is
removed two weeks later, because an open window may still run on it.

**Subagents** load the extensions of Pi's settings, as pi-subagents defines. When your settings say nothing about it (no
`packages` and no `subagents.defaultExtensions`), creampi gives them `web`, `files` and, when it is on, `claude`. The tracing
plugin is added unless your settings give them one already.

**pi-lens** keeps what it knows about a project in a folder per project under `~/.local/share/creampi/lens/`. By default it keeps
all projects in one folder and looks for each of them on disk at every start, which makes Pi stand still when one of them is on
a slow drive. A project you have not opened for sixty days is forgotten.

## creampi's own companion extension

creampi ships one small extension of its own, `creampi-bridge.ts`, embedded in the binary. It gives creampi a private
channel to Pi (for sign-in, the settings window, a few panels, and the session titles and `/btw` side questions, which
it answers with the running Pi's providers and sign-ins) and is loaded **only** when creampi starts Pi, with
`-e`; it is never added to your settings, so plain `pi` never shows a `creampi-*` command. `creampi install` copies it
to `~/.local/share/creampi/`, and `creampi doctor` says whether that copy matches the binary.

## For maintainers: changing the set

- **A version:** change it in `internal/pack/files/pack.json`, run `mise exec -- make pack-lock`, then
  `CREAMPI_TEST_DOWNLOAD=/tmp/set mise exec -- go test ./internal/pack -run RealInstall` and try it with
  `LIVE_PACK=1 scripts/live-env.sh run`.
- **An extension:** also add it to `Items()` in `internal/pack/pack.go`: a short name, what it adds, whether it is on, and which of
  its files, skills and prompts load. Name only the parts creampi wants: every skill costs context in every request.
- **Pi:** change `PiVersion` and the four checksums in `internal/pack/install.go` (GitHub lists them on the release), and the
  version in `.github/workflows/ci.yml`.
- **Tracing** is a copy of the Langfuse plugin's fork; `internal/pack/files/tracing/README.md` says what was changed.
