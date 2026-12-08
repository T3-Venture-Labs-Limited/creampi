#!/usr/bin/env bash
# Pictures of the sidebar (wide), the header and the details panel (100x30) for docs/images: creampi on a
# throwaway profile with the scripted fake model, in a scratch git repository with changes, captured from a
# detached tmux pane and rendered to PNG with headless Chromium. Usage:
#   scripts/look-shots.sh [BINARY] [SUFFIX]     e.g.  scripts/look-shots.sh ~/old/creampi before
# BINARY defaults to bin/creampi, SUFFIX to "after". Needs tmux, python3, chromium, ImageMagick and git.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
BIN="${1:-$PWD/bin/creampi}"; SUFFIX="${2:-after}"
CHROMIUM="${CHROMIUM:-$(command -v chromium || command -v chromium-browser || command -v google-chrome || true)}"
[ -n "$CHROMIUM" ] || { echo "chromium not found (set CHROMIUM=...)" >&2; exit 1; }
[ -x "$BIN" ] || { echo "no binary at $BIN" >&2; exit 1; }
work=/tmp/demo; rm -rf "$work"; mkdir -p "$work/app/work" "$work/app/agent/skills"
trap 'tmux -L shot kill-server 2>/dev/null || true; scripts/live-env.sh down >/dev/null 2>&1 || true; rm -rf "$work"' EXIT
export LIVE_ROOT="$work/app" CREAMPI_BIN="$BIN"
for n in alpha beta gamma delta; do
  mkdir -p "$work/app/agent/skills/$n"
  printf -- "---\nname: %s\ndescription: A demo skill called %s.\n---\nbody\n" "$n" "$n" > "$work/app/agent/skills/$n/SKILL.md"
done
(cd "$work/app/work" && git init -q -b main && git config user.email demo@example.com && git config user.name demo &&
  for i in 1 2 3 4 5 6 7 8; do printf 'package x\n' > "f$i.go"; done && git add . && git commit -q -m init &&
  for i in 1 2 3 4 5 6; do printf 'func f%d() {}\n' "$i" >> "f$i.go"; done && echo new > notes.md && echo new > todo.md && git rm -q f8.go)
shoot() { # name width height keys...
  local name="$1" w="$2" h="$3"; shift 3
  (cd "$work/app/work" && git checkout -q f2.go && printf 'func f2() {}\n' >> f2.go) # the scripted edit finds its text again
  tmux -L shot kill-server 2>/dev/null || true
  tmux -L shot -f /dev/null new-session -d -s shot -x "$w" -y "$h" \
    "cd '$PWD' && LIVE_ROOT='$LIVE_ROOT' CREAMPI_BIN='$BIN' COLORTERM=truecolor TERM=xterm-256color scripts/live-env.sh run"
  sleep 8
  local pane; pane="$(tmux -L shot list-panes -a -F '#{pane_id}' | head -1)"
  tmux -L shot send-keys -t "$pane" -l 'CALL read {"path":"f1.go"};;edit {"path":"f2.go","edits":[{"oldText":"package x","newText":"package y"}]}'; tmux -L shot send-keys -t "$pane" Enter; sleep 6
  for k in "$@"; do tmux -L shot send-keys -t "$pane" "$k"; sleep 1; done
  tmux -L shot capture-pane -t "$pane" -e -p > "$work/$name.txt"
  python3 scripts/ansi2html.py "$work/$name.txt" "$work/$name.html"
  "$CHROMIUM" --headless --no-sandbox --disable-gpu --hide-scrollbars --force-device-scale-factor=2 \
    --window-size=$((w * 9 + 30)),$((h * 20 + 20)) --screenshot="$work/$name.png" "file://$work/$name.html" >/dev/null 2>&1
  mkdir -p docs/images
  magick "$work/$name.png" -resize 1500x +repage "docs/images/$name-$SUFFIX.png"
  echo "docs/images/$name-$SUFFIX.png"
}
shoot sidebar 150 40
shoot header 100 30
shoot details 100 30 M-d
