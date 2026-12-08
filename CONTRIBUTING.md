# Contributing to creampi

Thanks for helping. This page is the short version; [`docs/development.md`](docs/development.md) has the detail and
[`AGENTS.md`](AGENTS.md) the rules for AI coding agents working in this repository.

## Set up

```sh
git clone https://github.com/T3-Venture-Labs-Limited/creampi.git
cd creampi
mise exec -- make hooks      # once: refuses a push that does not update CHANGELOG.md
mise exec -- make check      # fmt + vet + all tests
```

Run everything through `mise exec --` so the pinned Go version is used. To try your build without touching your real
Pi profile: `mise exec -- make build && scripts/live-env.sh run`.

## What a good change looks like

- **Small and explained.** Say what changed and why. What creampi promises is described in the user guides in
  `docs/`, so a change to it updates them. creampi's maintainers plan changes outside this repository; a contribution needs
  no spec.
- **Tested.** Unit tests for logic; UI changes use the golden tests (`go test ./internal/ui/... -update`, then read the
  diff). Tests that start a real Pi use the hermetic harness in `internal/harness`, never your own profile.
- **Documented.** The guide in `docs/` that covers the change is updated in the same push.
- **In the changelog.** One line under `## [Unreleased]` in `CHANGELOG.md`, for a user or a developer.
- **Not tied to your machine.** No hard-coded home folders, user names, branch prefixes, provider or profile names.
  A personal preference is a key in `config.json`. Features that need an optional Pi extension must work without it.
- **Portable.** Linux and macOS. OS-specific code goes behind build tags; check with `GOOS=darwin go vet ./...`.

## Adding an optional Pi extension to `creampi extensions`

Add an entry to `Catalog()` in `internal/addons/addons.go` (ID, title, what it adds and what happens without it, the
npm package and a version you have checked creampi against), then run `go test ./internal/addons/`. Update the table in
[`docs/extensions.md`](docs/extensions.md) and the README.

## Reporting a bug

Open an issue with the output of `creampi doctor --report --profile NAME` (it holds creampi's and Pi's versions, your OS, the
terminal, tmux's version when it can say, and what doctor finds), the steps, and what you expected. Add `--log` for the last
40 lines of the debug log when it may help; read it first, it hides your secrets and home folder but not everything.
You can also ask the agent in creampi: its `creampi` skill drafts the issue, shows you all of it, and files it only when you agree.
