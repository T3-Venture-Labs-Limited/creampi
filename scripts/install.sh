#!/usr/bin/env bash
# Install creampi from a clone of this repository.
#
#   ./scripts/install.sh              build from source (or download a release if no Go toolchain)
#   ./scripts/install.sh --release    download the latest release binary with the gh CLI
#   ./scripts/install.sh --source     build from source only
#   ./scripts/install.sh --no-doctor  skip the check at the end
#
# It puts the binary in ~/.local/bin and creampi's companion extension in
# ~/.local/share/creampi. It never changes Pi's settings, profiles or sessions.
set -euo pipefail

REPO_SLUG="T3-Venture-Labs-Limited/creampi"
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MODE="auto"
RUN_DOCTOR=1

say()  { printf '\033[1m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[33mwarning:\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[31merror:\033[0m %s\n' "$*" >&2; exit 1; }

for arg in "$@"; do
  case "$arg" in
    --release) MODE="release" ;;
    --source) MODE="source" ;;
    --no-doctor) RUN_DOCTOR=0 ;;
    -h|--help) sed -n '2,10p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown option: $arg (try --help)" ;;
  esac
done

case "$(uname -s)" in
  Linux) OS=linux ;;
  Darwin) OS=darwin ;;
  *) die "creampi supports Linux and macOS (this is $(uname -s))" ;;
esac
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  arm64|aarch64) ARCH=arm64 ;;
  *) die "unsupported CPU: $(uname -m)" ;;
esac

# Go needs to be 1.27 or newer to build creampi.
go_ok() {
  command -v go >/dev/null 2>&1 || return 1
  local v major minor
  v="$(go env GOVERSION 2>/dev/null | sed 's/^go//')"
  major="${v%%.*}"; minor="${v#*.}"; minor="${minor%%.*}"
  [[ "$major" =~ ^[0-9]+$ && "$minor" =~ ^[0-9]+$ ]] || return 1
  (( major > 1 || (major == 1 && minor >= 27) ))
}

build_from_source() {
  mkdir -p "$ROOT/bin"
  if command -v mise >/dev/null 2>&1; then
    say "Building with mise (it installs the Go version this repository pins)"
    # mise asks before it uses a .mise.toml it has not seen; this is the file you just cloned
    mise trust --yes "$ROOT/.mise.toml" >/dev/null 2>&1 || true
    local out
    out="$(cd "$ROOT" && mise install --yes 2>&1)" || { printf '%s\n' "$out" >&2; die "mise could not install the Go version this repository pins"; }
    (cd "$ROOT" && mise exec -- go build -trimpath -ldflags "-X main.version=$(version_string)" -o bin/creampi ./cmd/creampi)
  elif go_ok; then
    say "Building with $(go version)"
    (cd "$ROOT" && go build -trimpath -ldflags "-X main.version=$(version_string)" -o bin/creampi ./cmd/creampi)
  else
    return 1
  fi
}

version_string() {
  local base="0.1.0-dev" rev
  rev="$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || true)"
  [ -n "$rev" ] && echo "$base+$rev" || echo "$base"
}

download_release() {
  command -v gh >/dev/null 2>&1 || return 1
  gh auth status >/dev/null 2>&1 || { warn "gh is not signed in (run: gh auth login)"; return 1; }
  local tmp asset
  tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' RETURN
  say "Downloading the latest release for ${OS}/${ARCH}"
  gh release download --repo "$REPO_SLUG" --pattern "creampi_*_${OS}_${ARCH}.tar.gz" --pattern "checksums.txt" --dir "$tmp" 2>/dev/null || return 1
  asset="$(ls "$tmp"/creampi_*_"${OS}"_"${ARCH}".tar.gz 2>/dev/null | head -1)"
  [ -n "$asset" ] || return 1
  if [ -f "$tmp/checksums.txt" ]; then
    (cd "$tmp" && grep " $(basename "$asset")\$" checksums.txt | { shasum -a 256 -c - 2>/dev/null || sha256sum -c - 2>/dev/null; }) >/dev/null \
      || die "checksum of $(basename "$asset") does not match checksums.txt"
  fi
  mkdir -p "$ROOT/bin"
  tar -xzf "$asset" -C "$tmp"
  install -m 755 "$tmp/creampi" "$ROOT/bin/creampi"
}

case "$MODE" in
  source)  build_from_source || die "no Go 1.27+ toolchain found. Install mise (https://mise.jdx.dev) or Go 1.27+, or use --release" ;;
  release) download_release  || die "could not download a release (is gh installed and signed in, and has a release been published?)" ;;
  auto)
    if ! build_from_source; then
      warn "no Go 1.27+ toolchain or mise found; trying a release download instead"
      download_release || die "could not build or download creampi.
  Either install mise (https://mise.jdx.dev) or Go 1.27+ and run this again,
  or install the gh CLI, run 'gh auth login', and use: ./scripts/install.sh --release"
    fi ;;
esac

say "Installing"
"$ROOT/bin/creampi" install

if ! command -v pi >/dev/null 2>&1; then
  warn "Pi is not on your PATH. creampi is a front end for Pi and needs it:"
  warn "  curl -fsSL https://pi.dev/install.sh | sh        (or: npm install -g --ignore-scripts @earendil-works/pi-coding-agent)"
fi

if [ "$RUN_DOCTOR" = 1 ]; then
  say "Checking your setup"
  # a failing check is information, not a reason to fail the install
  "$HOME/.local/bin/creampi" doctor || true
fi

say "Done. Start it with: creampi"
echo "    Optional features (fleet window, diagnostics, memory...):  creampi extensions"
