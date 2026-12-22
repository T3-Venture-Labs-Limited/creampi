# AGENTS.md

## Project orientation

Creampi is a complete, opinionated version of the Pi coding agent: a Go terminal UI that brings the Pi it runs on and a fixed set of extensions. Pi remains the agent engine and runs as a child process in RPC mode; creampi owns presentation, session coordination, the choice of Pi and extensions, and companion-extension features. The Go module requires Go 1.27, with Go 1.27.3 pinned by mise.

## Commands

Run repository commands through mise so the pinned Go version is used:

```sh
mise exec -- make build  # build bin/creampi
mise exec -- make test   # go test ./...
mise exec -- make vet    # go vet ./...
mise exec -- make fmt    # fail if any Go file needs gofmt
mise exec -- make check  # fmt + vet + all tests
mise exec -- make install # copy bin/creampi to ~/.local/bin/creampi
scripts/install.sh        # what a user runs: build (or download), install, doctor
```

`bin/creampi install` is the application installer documented in the README. It installs the binary and embedded extension under the user's creampi locations and downloads the pinned Pi and extensions there (`internal/pack`), without changing Pi settings or sessions. `creampi doctor` is a static environment check and does not start Pi. `creampi extensions` lists the set, switches items and adds the user's own paths, all in creampi's `config.json`.

For a manual, isolated UI check, build first and use:

```sh
scripts/live-env.sh run
```

This creates a throwaway Pi profile and runs a local fake model. `LIVE_PACK=1` runs it with creampi's own Pi and extensions; without it the Pi on `PATH` runs. `LIVE_MEMORY=1`, `LIVE_SESSIONS=1`, `LIVE_SUBAGENTS=1`, and `LIVE_COPY=1` select the script's documented optional fixtures. Use `scripts/live-env.sh down` afterward; `reset` removes its scratch profile.

## Architecture and control flow

- `cmd/creampi/main.go` is the composition root. It resolves sessions, acquires the session lock, starts the bridge, opens the Bubble Tea program, starts Pi behind the open window, and forwards process, bridge, shell, and crash events into the app.
- `internal/rpc/` starts and communicates with Pi. `Client` frames Pi stdout JSON, correlates RPC responses, forwards queued events, captures a bounded stderr tail, and owns shutdown. Keep Pi's stdout protocol-clean.
- `internal/proc/` owns the lifecycle of one Pi child process. It tracks the active session and working directory, waits for `get_state` on startup, restarts sessions/forks, and reports unexpected exits.
- `internal/bridge/` is the Go endpoint of the optional Unix-socket protocol for `extension/creampi-bridge.ts`, which is embedded into the binary by `extension/embed.go`. The bridge is capability-based: UI/backend code must continue working when no extension is connected.
- `internal/pack/` is the set of extensions creampi brings and the Pi they run on: versions, checksums, download and launch arguments.
- `internal/ui/app/` is the Bubble Tea model and its backend boundary. `Backend` lets UI tests use a fake backend instead of Pi; `RunnerBackend` adapts Pi RPC, locks, the runner, and bridge features. Other `internal/ui/` packages contain the focused renderers and controls.
- Domain packages under `internal/` handle Pi sessions and indexes (`pi/`), session locks (`lock/`), configuration (`config/`), shell sessions (`shell/`, `shelltool/`), settings, skills/packages, MCP, OpenSpec, worktrees, subagents, and install/doctor support.

Primary event path: Pi stdout → `rpc.Client.Events()` → the runner's `OnClient` callback → `app.PiEvent` → Bubble Tea model. Bridge pushes and runner crashes become corresponding app messages. Actions go in the reverse direction through `app.Backend` to Pi RPC or a bridge call.

## Important implementation constraints

- The window opens before Pi is ready: nothing in `main` may wait for Pi before `prog.Run`, and until `StartedMsg` the model has no backend (`app/starting.go`).
- Pi is started with `--mode rpc` and creampi excludes Pi's `interactive_shell`; do not treat Pi as an in-process library.
- Session-changing operations must keep the runner's tracked session state and the session lock synchronized. Follow `RunnerBackend`'s existing `Sync`, `follow`, and lock-switching paths instead of issuing a bare session-changing RPC call.
- The extension is loaded only for creampi-launched Pi sessions. It must never write to stdout because stdout is Pi's RPC stream, and it must not expose `CREAMPI_SOCK` or `CREAMPI_TOKEN` to tools or subagent children.
- Bridge methods are optional and feature-gated through the connected extension's hello. Return or handle `bridge.ErrNoBridge` rather than assuming a bridge exists.
- `rpc.Client` applies a 30-second default timeout when callers supply no deadline, except for `prompt`, `compact`, `abort`, and `bash`. Supply a context deadline where a different timeout is required.
- The UI must remain responsive while external work waits. In particular, tests drive commands asynchronously where an extension request can wait for a UI dialog.

## Testing conventions

Most packages use normal Go unit tests. Tests requiring real Pi use `internal/harness`, which creates a temporary HOME/XDG/Pi profile, runs a fake local OpenAI-compatible model, sets `PI_OFFLINE=1`, and cleans up automatically. Use `harness.PiPath(t)` for these tests; it skips when `pi` is absent from `PATH`.

The harness deliberately passes through only PATH, terminal/locale variables, and TZ. It excludes inherited `ORCA_*`, `PI_*`, `CREAMPI_*`, and XDG variables. Set `CREAMPI_TEST_TMP` only when a different scratch root is needed.

UI tests commonly use ANSI-stripped golden output via `github.com/charmbracelet/x/exp/golden`. Preserve exact layout behavior: tests verify every rendered screen has the requested number of rows and no row exceeds the requested terminal width. Golden data is colocated under the relevant package's `testdata/` directory.

## Documentation and changelog

- **Every push updates `CHANGELOG.md`** under `## [Unreleased]`. `scripts/hooks/pre-push` refuses a push that does not; install it with `mise exec -- make hooks`, and check ahead with `mise exec -- make changelog`.
- User-facing behaviour is documented in `README.md` and `docs/` (`getting-started`, `usage`, `configuration`, `architecture`, `development`). Update the matching guide in the same push as the change; `docs/development.md` lists which guide covers what.

## Planning and verification

creampi's maintainers plan changes outside this repository; a contribution needs no spec. What creampi promises is described in the user guides in `docs/`, so a change to behavior updates the matching guide.

Read Pi's own documentation, installed with Pi, before altering an integration with Pi rather than inferring Pi or terminal behavior from the Go code alone. When you verify something against a real terminal or a real Pi, say plainly in the pull request what was and was not verified.

## Nothing here may depend on one person's machine

creampi is used by more than its author. Do not hard-code a home folder, a user name, a branch prefix, or a provider or model preference. creampi has opinions (which extensions it brings, how a turn is shown), but they must be right for every user: a personal choice is a key in `config.json` (see `docs/configuration.md`). Test fixtures use neutral names. Tests that need a real Pi package find it with `harness.InstalledPackage` and skip when it is absent. A feature that shows an extension's work must work, and say so, when that extension is off (`creampi extensions off NAME`) or the user runs their own Pi (`extensions.source`); the set is `internal/pack`.

## Platforms

creampi builds for Linux and macOS (amd64 and arm64). Use build tags for anything OS-specific (see `internal/shell/sysattr_*.go`) and check with `GOOS=darwin go vet ./...`. CI runs the tests on both.
