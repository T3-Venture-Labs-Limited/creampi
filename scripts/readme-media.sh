#!/usr/bin/env bash
# Regenerate the README's pictures in docs/images: creampi on a throwaway profile (scripts/live-env.sh) with the
# scripted fake model playing scripts/readme-media/scenario.json in a copy of the small demo project in
# scripts/readme-media/project. Each picture is a detached tmux pane captured with `capture-pane -e`, turned into HTML
# by scripts/ansi2html.py and drawn by headless Chromium; the animations are such captures taken in a loop and joined
# by ffmpeg. Usage:
#   scripts/readme-media.sh [TARGET...]     TARGET: chat panels themes hero turn subagents (default: all, in that order)
# chat, turn and subagents start from a fresh profile; panels, themes and hero continue the sessions chat leaves.
# Needs: tmux, python3, chromium (or CHROMIUM=...), ImageMagick (magick), ffmpeg, git and a built bin/creampi.
# subagents also needs pi-subagents in your default Pi profile (LIVE_SUBAGENTS=1 in scripts/live-env.sh).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
repo="$PWD"
CHROMIUM="${CHROMIUM:-$(command -v chromium || command -v chromium-browser || command -v google-chrome || true)}"
[ -n "$CHROMIUM" ] || { echo "chromium not found (set CHROMIUM=...)" >&2; exit 1; }
[ -x bin/creampi ] || { echo "build first: make build" >&2; exit 1; }
for t in tmux magick ffmpeg git; do command -v "$t" >/dev/null || { echo "$t not found" >&2; exit 1; }; done
targets="${*:-chat panels themes hero turn subagents}"
out="$repo/docs/images"; mkdir -p "$out"
media="$repo/scripts/readme-media"
# a short fixed path: it shows in the pictures, so it must not reveal who ran this
work=/tmp/demo
export LIVE_ROOT="$work/app" FAKE_LLM_SCRIPT="$media/scenario.json"
cleanup() { tmux -L shot kill-server 2>/dev/null || true; scripts/live-env.sh down >/dev/null 2>&1 || true; rm -rf "$work"; }
trap cleanup EXIT

fresh() { # a new throwaway profile and a fresh copy of the demo project, a git repository with one commit
  cleanup
  mkdir -p "$LIVE_ROOT/work"
  cp -r "$media/project/." "$LIVE_ROOT/work/"
  (cd "$LIVE_ROOT/work" && git init -q -b main && git config user.email demo@example.com && git config user.name demo &&
    git add . && git commit -q -m "tally: add up a column of a CSV file" &&
    printf '\nExit status 1 means the settings or a row could not be read.\n' >> README.md)
}

# The size of one terminal cell as ansi2html draws it, measured once: ten rows of a hundred full blocks.
calibrate() {
  local t="$work/cal"; mkdir -p "$t"
  python3 -c 'print("\n".join(["█" * 100] * 10))' > "$t/cal.txt"
  python3 scripts/ansi2html.py "$t/cal.txt" "$t/cal.html" --bg '#000000' --fg '#ffffff'
  "$CHROMIUM" --headless --no-sandbox --disable-gpu --hide-scrollbars --force-device-scale-factor=1 \
    --window-size=1400,400 --screenshot="$t/cal.png" "file://$t/cal.html" >/dev/null 2>&1
  read -r cw lh < <(magick "$t/cal.png" -trim -format '%w %h' info: | awk '{printf "%.3f %.3f\n", $1/100, $2/10}')
}

# start COLS ROWS [VAR=value...] [-- creampi args...]: creampi in a detached tmux pane, background from SCHEME if set
start() {
  local w="$1" h="$2"; shift 2
  local env=() args=()
  while [ $# -gt 0 ] && [ "$1" != "--" ]; do env+=("$1"); shift; done
  [ "${1:-}" = "--" ] && shift
  args=("$@")
  tmux -L shot kill-server 2>/dev/null && sleep 0.5 || true
  tmux -L shot -f /dev/null new-session -d -s shot -x "$w" -y "$h" "sleep 600"
  if [ -n "${SCHEME:-}" ]; then # so creampi's background-colour query is answered with the scheme's colours
    local bg fg
    bg="$(sed -n 's/^background *= *//p' "$SCHEME")"; fg="$(sed -n 's/^foreground *= *//p' "$SCHEME")"
    tmux -L shot set -g window-style "bg=$bg,fg=$fg"
  fi
  tmux -L shot respawn-pane -k -t shot \
    "cd '$repo' && env ${env[*]} COLORTERM=truecolor TERM=xterm-256color scripts/live-env.sh run ${args[*]}"
  cols=$w rows=$h
  sleep 7
}
pane() { tmux -L shot list-panes -t shot -F '#{pane_id}' | head -1; }
key() { tmux -L shot send-keys -t "$(pane)" "$@"; sleep 1; }
type_slowly() { # type TEXT a character at a time, as a person would
  local s="$1" i
  for ((i = 0; i < ${#s}; i++)); do tmux -L shot send-keys -t "$(pane)" -l "${s:i:1}"; sleep 0.045; done
}
say() { tmux -L shot send-keys -t "$(pane)" -l "$1"; tmux -L shot send-keys -t "$(pane)" Enter; sleep "$2"; }

# capture FILE.txt: the pane's text with its colours, and its cursor in FILE.txt.cursor when the cursor shows
capture() {
  tmux -L shot capture-pane -t "$(pane)" -e -p > "$1"
  tmux -L shot display -p -t "$(pane)" '#{cursor_flag} #{cursor_x},#{cursor_y}' |
    awk '$1 == 1 { print $2 }' > "$1.cursor"
}
# draw CAPTURE.txt OUT.png SCALE: the capture as a picture of the whole terminal, SCALE pixels a CSS pixel
draw() {
  local html="${1%.txt}.html" opts=(--rows "$rows")
  [ -n "${SCHEME:-}" ] && opts+=(--scheme "$SCHEME")
  [ -s "$1.cursor" ] && [ -z "${NOCURSOR:-}" ] && opts+=(--cursor "$(cat "$1.cursor")")
  python3 scripts/ansi2html.py "$1" "$html" "${opts[@]}"
  local ww wh
  ww="$(awk -v c="$cols" -v w="$cw" 'BEGIN { printf "%d", c * w + 44 + 0.999 }')"
  wh="$(awk -v r="$rows" -v h="$lh" 'BEGIN { printf "%d", r * h + 36 + 0.999 }')"
  "$CHROMIUM" --headless --no-sandbox --disable-gpu --hide-scrollbars --force-device-scale-factor="$3" \
    --window-size="$ww,$wh" --screenshot="$2" "file://$html" >/dev/null 2>&1
}
resize() { tmux -L shot resize-window -t shot -x "$1" -y "$2"; cols=$1 rows=$2; sleep 1.5; }
# shot NAME WIDTH: capture the pane now and save it as docs/images/NAME.png, WIDTH pixels wide, 256 colours
# (shot_later NAME WIDTH saves the capture made by `capture "$work/NAME.txt"` earlier)
shot() { capture "$work/$1.txt"; shot_later "$@"; }
shot_later() {
  draw "$work/$1.txt" "$work/$1-raw.png" 2
  magick "$work/$1-raw.png" -resize "$2x" -dither None -colors 256 -strip "PNG8:$out/$1.png"
  echo "docs/images/$1.png $(du -k "$out/$1.png" | cut -f1)K"
}

# Recording: capture the pane every 80 ms while RECORDING exists; then each different screen is drawn once and
# ffmpeg shows it for as long as it was on screen.
record_start() {
  rm -rf "$work/frames"; mkdir -p "$work/frames"; touch "$work/RECORDING"
  ( while [ -e "$work/RECORDING" ]; do capture "$work/frames/$(date +%s%N).txt"; sleep 0.08; done ) &
  recorder=$!
}
record_stop() { rm -f "$work/RECORDING"; wait "$recorder" || true; }
# gif NAME WIDTH [HOLD]: the recording as docs/images/NAME.gif, WIDTH pixels wide, its last screen held HOLD seconds
gif() {
  local name="$1" width="$2" hold="${3:-2.5}" prev="" prevt="" n=0 f t list="$work/list.txt"
  : > "$list"
  for f in $(ls "$work/frames"/*.txt | sort); do
    t="$(basename "$f" .txt)"
    if [ -n "$prev" ] && cmp -s "$f" "$prev" && cmp -s "$f.cursor" "$prev.cursor"; then continue; fi
    if [ -n "$prev" ]; then
      echo "duration $(awk -v a="$prevt" -v b="$t" 'BEGIN { printf "%.3f", (b - a) / 1e9 }')" >> "$list"
    fi
    n=$((n + 1)); draw "$f" "$work/frames/f$n.png" 1.5
    echo "file '$work/frames/f$n.png'" >> "$list"
    prev="$f" prevt="$t"
  done
  echo "duration $hold" >> "$list"; echo "file '$work/frames/f$n.png'" >> "$list"
  ffmpeg -loglevel error -y -f concat -safe 0 -i "$list" \
    -vf "fps=12,scale=$width:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle" \
    "$out/$name.gif"
  echo "docs/images/$name.gif $(du -k "$out/$name.gif" | cut -f1)K ($n screens)"
}

calibrate
for target in $targets; do case "$target" in
  chat) # the main screenshot: a folded turn with a table, a turn with an edit, the sidebar with the change
    fresh
    start 150 54; say 'Which Go version does tally need?' 6 # two earlier sessions, for the session browser and history
    start 150 54; say 'What does tally print when a row is bad?' 6
    start 150 54
    say 'How does tally read its settings?' 9
    say 'Make the delimiter default to a tab for .tsv input' 6
    shot creampi 1700
    ;;
  turn) # a prompt typed, the tools running, the answer streaming, the finished turn folding
    fresh
    start 120 30
    record_start
    sleep 0.3
    type_slowly 'How does tally read its settings?'
    sleep 0.5; tmux -L shot send-keys -t "$(pane)" Enter
    sleep 6
    record_stop; gif turn 1400 2.5
    ;;
  subagents) # three background children in the subagent block as they work, then the fleet window on one of them
    fresh
    start 110 22 LIVE_SUBAGENTS=1
    say 'Review tally before the release: the parser, the tests and the README.' 5.5
    record_start; sleep 8; record_stop
    resize 130 34; key C-f; key j; capture "$work/fleet.txt"
    resize 110 22; gif subagents 1400 1.5
    cols=130 rows=34; shot_later fleet 1600
    ;;
  panels) # the settings, the commands, the sessions and the diff viewer, and prompt history, on the chat's session
    start 110 30 -- -c
    key F2; sleep 1; shot panel-settings 1400; key Escape
    key C-p; sleep 1; shot panel-commands 1400; key Escape
    key C-s; sleep 2; shot panel-sessions 1400; key Escape
    key C-p; tmux -L shot send-keys -t "$(pane)" -l '/diff'; sleep 1; key Enter; sleep 1.5; key J
    NOCURSOR=1 shot panel-diff 1400; key Escape # tmux reports the cursor at the bottom left here; a blink would hide it
    key C-r; sleep 1; shot history 1400; key Escape
    ;;
  themes) # the same session in six of the built-in colour schemes, as a grid
    label_font="$(fc-match -f '%{file}' 'monospace' 2>/dev/null || true)"
    tiles=()
    for pack in tokyonight catppuccin-latte gruvbox-dark rose-pine github-light dracula; do
      SCHEME="internal/ui/theme/packs/$pack" start 120 32 -- -c --ui-theme "$pack"
      SCHEME="internal/ui/theme/packs/$pack" shot "theme-$pack" 900 >/dev/null
      magick "$out/theme-$pack.png" -gravity south -background '#16161e' -fill '#c8c3bc' ${label_font:+-font "$label_font"} \
        -pointsize 26 -splice 0x48 -annotate +0+8 "$pack" "$work/tile-$pack.png"
      rm "$out/theme-$pack.png"; tiles+=("$work/tile-$pack.png")
    done
    magick montage "${tiles[@]}" -tile 2x3 -geometry +14+14 -background '#16161e' "$work/themes.png"
    magick "$work/themes.png" -resize 1600x -dither None -colors 256 -strip "PNG8:$out/themes.png"
    echo "docs/images/themes.png $(du -k "$out/themes.png" | cut -f1)K"
    ;;
  hero) # the banner: the logo, the name and the promise beside a real capture of the chat
    start 104 30 -- -c
    capture "$work/hero.txt"; draw "$work/hero.txt" "$work/hero-shot.png" 2
    python3 - "$work/hero.html" "$work/hero-shot.png" "$repo/assets/brand/mark.svg" <<'PY'
import sys
page, shot, mark = sys.argv[1:]
open(page, "w", encoding="utf-8").write(f"""<!doctype html><meta charset="utf-8">
<body style="margin:0;width:1280px;height:520px;overflow:hidden;font-family:'Maple Mono NF','JetBrains Mono','DejaVu Sans Mono',monospace;
  background:radial-gradient(ellipse at 15% 30%,#2b1f2b 0,rgba(22,22,30,0) 55%),radial-gradient(ellipse at 95% 100%,#14282b 0,rgba(22,22,30,0) 50%),#16161e">
<div style="position:absolute;left:64px;top:0;bottom:0;width:430px;display:flex;flex-direction:column;justify-content:center">
  <img src="file://{mark}" style="width:120px;image-rendering:pixelated">
  <div style="color:#fff5ea;font-size:64px;font-weight:800;margin:22px 0 10px;letter-spacing:-1px">creampi</div>
  <div style="color:#c8c3bc;font-size:21px;line-height:1.45">A terminal front end for the<br>Pi coding agent</div>
  <div style="margin-top:20px;color:#77737f;font-size:15px"><span style="color:#f7a1be">chat</span> &middot;
    <span style="color:#65c4c8">subagents</span> &middot; <span style="color:#ffe3c4">panels</span> &middot;
    <span style="color:#c8c3bc">mouse</span></div>
</div>
<div style="position:absolute;left:520px;top:40px;width:712px;border-radius:12px;overflow:hidden;border:1px solid #34323f;
  box-shadow:0 24px 60px rgba(0,0,0,.55);background:#11111b">
  <div style="height:30px;background:#1d1c27;display:flex;align-items:center;gap:8px;padding-left:14px">
    <span style="width:11px;height:11px;border-radius:50%;background:#f7a1be"></span>
    <span style="width:11px;height:11px;border-radius:50%;background:#ffe3c4"></span>
    <span style="width:11px;height:11px;border-radius:50%;background:#65c4c8"></span></div>
  <img src="file://{shot}" style="display:block;width:712px">
</div>
</body>""")
PY
    "$CHROMIUM" --headless --no-sandbox --disable-gpu --hide-scrollbars --force-device-scale-factor=2 \
      --window-size=1280,520 --screenshot="$work/hero.png" "file://$work/hero.html" >/dev/null 2>&1
    magick "$work/hero.png" -resize 1800x -dither None -colors 256 -strip "PNG8:$out/hero.png"
    echo "docs/images/hero.png $(du -k "$out/hero.png" | cut -f1)K"
    ;;
  *) echo "unknown target: $target" >&2; exit 2 ;;
esac; done
