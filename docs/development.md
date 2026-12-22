# Development

## Build and check

Run everything through mise so the pinned Go version (1.27.3) is used.

```sh
mise exec -- make build     # builds bin/creampi
mise exec -- make test      # go test ./...
mise exec -- make vet       # go vet ./...
mise exec -- make fmt       # fails if any Go file needs gofmt
mise exec -- make check     # fmt + vet + all tests
mise exec -- make install   # copies bin/creampi to ~/.local/bin/creampi
mise exec -- make hooks     # install the git hooks (once per clone)
mise exec -- make changelog # what the pre-push hook checks, for what you have not pushed
```

`bin/creampi install` is the application installer. It installs the binary and the embedded extension under the
user's creampi locations and changes nothing in Pi. `creampi doctor` is a static check and does not start Pi.

A running creampi keeps the binary it started from. After `make install`, quit and start it again.

## Testing

- Most packages use ordinary Go tests.
- Tests that need real Pi use `internal/harness`, which makes a temporary HOME, XDG and Pi profile, runs a fake local
  OpenAI-compatible model, sets `PI_OFFLINE=1` and cleans up. Use `harness.PiPath(t)`; it skips when `pi` is not on
  `PATH`. The harness passes through only `PATH`, terminal and locale variables and `TZ`; it excludes inherited
  `ORCA_*`, `PI_*`, `CREAMPI_*` and XDG variables. Set `CREAMPI_TEST_TMP` for another scratch root.
- Some tests drive a real extension package (`pi-subagents`, `pi-lens`, `pi-memory`). They find it with
  `harness.InstalledPackage` (the packages of your own `~/.pi/agent`, or `CREAMPI_TEST_PKGS`) and skip when it is absent, which is the
  case in CI. Two of them (the background-child tests in `internal/ui/app`) start real pi-subagents children; they pass
  with the Pi from mise, but with an npm-installed Pi 1.3.0 to 1.5.0 the child failed to start on one
  machine (not investigated), so treat a failure of just those two as a local setup question first.
- Two bridge tests (`TestReloadAppliesPackageFiltersMcpTogglesAndModelsOnTheSameSession` and
  `TestEnabledModelsNeedsARestartNotAReload`) assert that a `reload` picks up an edited `models.json`. That holds with
  the Pi from the installer or mise and with an npm-installed Pi on Node 26, but not with an npm-installed Pi on
  Node 22 or 24 (Pi's behaviour, not creampi's). CI uses Node 26. If you see only those two fail, check your Node.
- Time-budget tests (keystroke cost, long-reply frames, a 2000-item transcript) fail when over budget on your machine
  and only log when the `CI` variable is set, because shared runners are slower.
- Tests are written to run on Linux and macOS: use `cat -t` rather than GNU-only flags, bash for scripts that need
  it, and call `harness.UseCanonicalTempDir()` from a package's `TestMain` if it compares `t.TempDir()` with a path git
  or Pi reports.
- UI tests compare ANSI-stripped output with golden files (`github.com/charmbracelet/x/exp/golden`) kept in the
  package's `testdata/`. Update them deliberately with `go test ./internal/ui/... -update`, then read the diff. The
  tests also assert that every rendered screen has exactly the requested number of rows and no row exceeds the
  terminal width, so layout changes must keep both true.
- UI tests drive `app.Model` through a fake `Backend`, never through Pi. Where an extension request can wait for a
  dialog, drive the command asynchronously.
- A test that depends on timing asserts a generous limit, not a tight one.

- `CREAMPI_TEST_DOWNLOAD=/tmp/set go test ./internal/pack -run RealInstall` downloads the real extension set and Pi, as a new user's
  first start does. It is skipped otherwise, because it needs the network.

### A manual check on a throwaway profile

To try creampi as this checkout is, with one command and nothing of yours touched:

```sh
scripts/try.sh              # builds, starts a fake model and a fake Langfuse server, prints what to type, runs creampi
scripts/try.sh --reset      # the same from a fresh profile
```

It leaves your Pi profile, sessions and installed creampi alone. (It runs your real `pi` binary, so do not confirm `/update pi`
in it.) A new build run from `bin/creampi` against your real profile uses the companion extension that `creampi install` put
in `~/.local/share/creampi/`, not the one built into the new binary: after a change to `extension/creampi-bridge.ts`, run
`scripts/install.sh` first or the new companion features (the creampi skill, `/context`) will not be there.

The pieces `try.sh` uses, one by one:

```sh
scripts/live-env.sh run     # throwaway Pi profile + scripted fake model
scripts/live-env.sh down    # stop the fake model; `reset` also removes the scratch profile
```

Fixtures: `LIVE_PACK=1` (creampi's own Pi and extensions, as a user has them; without it your `pi` runs with the scratch profile's packages), `LIVE_LANGFUSE=1` (a fake Langfuse server, `scripts/fake_langfuse.py`, for `ga`; its log is `langfuse.log` in the profile's folder), `LIVE_MEMORY=1` (pi-memory), `LIVE_SESSIONS=1` (session manager), `LIVE_SUBAGENTS=1` (pi-subagents) and
`LIVE_COPY=1` (a sanitized copy of your real settings). `LIVE_COPY`, `LIVE_MEMORY`, `LIVE_SESSIONS` and `LIVE_SUBAGENTS` read
from your default Pi profile (`~/.pi/agent`), not from another profile. `CREAMPI_TIMING=1` passes through to creampi. In the fake model
type `MD` for a Markdown reply (add `THINK` for reasoning), `SLOW` for a slow reply, or `CALL tool {json}` for tool
calls (`CALL SAY words;;tool {json}` writes the words first: a note before the calls). With `FAKE_LLM_SCRIPT` set to a
JSON file, a prompt can also play a scripted turn of several steps (the format is at the top of `scripts/fake_llm.py`).
With `LIVE_SUBAGENTS=1` the fake model can start background `subagent` runs, whose children use the fake model too;
a foreground run failed to start its child with the Pi from mise when this was written. Subagent behaviour is
therefore checked with recorded events in `testdata/subagents/` and, for the real thing, by hand.

To drive a live creampi from a script, send real mouse and key bytes to the tmux pane with `tmux send-keys -l`, for
example an SGR mouse press `\033[<0;5;8M`, motion `\033[<32;12;8M` and release `\033[<0;12;8m`.

### The README's pictures

The pictures and animations in `docs/images` that the README shows are made by one script, from real creampi runs:

```sh
mise exec -- make build
scripts/readme-media.sh                 # all of them, about five minutes
scripts/readme-media.sh chat hero       # only some: chat panels themes hero turn subagents
```

Each target starts creampi on a throwaway profile (`scripts/live-env.sh`) in a detached tmux pane on its own socket
(`tmux -L shot`), in a copy of the small demo project in `scripts/readme-media/project`, with the fake model playing
`scripts/readme-media/scenario.json`. It sends the keys, captures the pane with `tmux capture-pane -e`, turns the
capture into HTML with `scripts/ansi2html.py` (with `--scheme`, in a terminal colour scheme's colours) and draws it
with headless Chromium; ImageMagick sizes and quantises the PNGs. The animations are captures taken every 80 ms, each
different screen drawn once and joined by ffmpeg. The work folder is the fixed `/tmp/demo`, because its path shows in
the pictures and must not say who made them; the script removes it when it ends. `panels`, `themes` and `hero`
continue the sessions `chat` leaves, so run them after `chat` in the same call. `subagents` needs pi-subagents in your
default Pi profile. Look at every picture before you commit it: nothing from your own profile, home folder or
sessions may show.

`scripts/look-shots.sh` makes the before-and-after pictures of the sidebar, header and details panel that
`docs/usage.md` links to.

## Planning

creampi's maintainers plan changes outside this repository; a contribution needs no spec. What creampi promises is
described in the user guides in `docs/`, so a change to behaviour updates the matching guide (see below).

## Documentation and changelog

**Every push updates `CHANGELOG.md`.** Add one or more lines under `## [Unreleased]`, in the right group (Added,
Changed, Fixed, Removed), written for a user of creampi or a developer on it, and say what changed rather than which
files.

A git hook enforces it. Install it once per clone:

```sh
mise exec -- make hooks
```

From then on `git push` is refused when none of the commits being pushed touches `CHANGELOG.md`, or when
`[Unreleased]` is empty. `make changelog` runs the same check before you push. `git push --no-verify` skips the hook
for an emergency; say why in the commit message.

When you cut a tagged release, rename `[Unreleased]` to the version and date, and start a new empty `[Unreleased]`.

**Docs move with behaviour.** A change that alters what a user sees, a key, a setting, a flag or a file creampi
writes updates the matching guide in the same push:

| If you change… | Update… |
|---|---|
| Install steps, flags, troubleshooting | `docs/getting-started.md` and the README |
| Keys, mouse, panels, subagent views, commands | `docs/usage.md` |
| `config.json`, settings, environment variables, files written | `docs/configuration.md` |
| The extensions creampi brings, their versions, or `creampi extensions` | `docs/extensions.md` |
| Packages, control flow, rules about Pi, the bridge or layout | `docs/architecture.md` (and `AGENTS.md` if it is a rule for agents) |
| Build, test or release steps | this file |

## Conventions

- Keep Pi's stdout protocol-clean. The companion extension never writes to stdout and never uses `console.log`.
- Session-changing operations go through `RunnerBackend`'s `Sync`, `follow` and lock-switching paths.
- Bridge methods are optional: handle `bridge.ErrNoBridge`.
- Keep the UI responsive: anything that waits on disk, a process or the network is a `tea.Cmd`, not inline work.
- Read Pi's documentation (installed with Pi) before changing anything on the Pi side.
- Commit messages say what changed and why.

## Releases

Releases are built by GitHub Actions (`.github/workflows/release.yml`). To publish one:

1. Move `[Unreleased]` in `CHANGELOG.md` under a new `## [X.Y.Z] - date` heading and start an empty `[Unreleased]`.
2. Tag and push: `git tag vX.Y.Z && git push origin vX.Y.Z`.

The workflow runs `scripts/dist.sh X.Y.Z`, which builds `creampi_X.Y.Z_<os>_<arch>.tar.gz` for Linux and macOS on amd64
and arm64 plus `checksums.txt`, and attaches them to a GitHub release (a version with a `-` in it is a pre-release).
`./scripts/install.sh --release` downloads from there. Run the workflow by hand ("Run workflow") to only build the
archives and keep them as a build artifact. Locally: `mise exec -- make dist VERSION=0.1.0`.

CI (`.github/workflows/ci.yml`) runs `make check` on Linux and macOS with the Pi version creampi is tested with, builds
all four targets, and on a pull request checks the changelog.
