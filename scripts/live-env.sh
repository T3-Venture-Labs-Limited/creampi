#!/usr/bin/env bash
# Throwaway profile + fake model for LIVE checks of creampi (tmux or a real terminal).
# Never touches the real Pi profile. Usage:
#   scripts/live-env.sh up        # create profile, start fake model, print env file path
#   scripts/live-env.sh run [args]# run bin/creampi inside that profile (use in a terminal)
#   scripts/live-env.sh down      # stop fake model
#   scripts/live-env.sh plain ... # run the REAL pi (not creampi) in the same profile
# Set LIVE_SESSIONS=1 to load pi-session-manager (live-session claims, /sessions).
# Set LIVE_SUBAGENTS=1 to load pi-subagents (fleet panel checks).
# Set LIVE_MEMORY=1 to load pi-memory (read-only package path) so quitting shows "saving memory…".
# Set LIVE_PACK=1 to run with creampi's own Pi and extensions, as a user does (downloaded once into LIVE_PACK_DIR, default
#   $ROOT/data); without it the Pi of your PATH runs with the throwaway profile's packages, which most checks want.
# Set LIVE_TMUX=1 to keep $TMUX and $TMUX_PANE (env -i drops them), for checks that open a tmux pane.
# Set LIVE_PI=/path/to/pi to run another pi than the one mise or PATH gives (a wrapper that fakes `pi update --self`).
# Set CREAMPI_BIN=/path/to/creampi to run another build than bin/creampi (a before-and-after comparison).
# Set LIVE_REAL_HOME=1 to keep your real $HOME (the profile, state and config stay in the throwaway folder), for tools
#   that look for their own data there, such as terminal-browser finding the browsers already open.
# Set LIVE_LANGFUSE=1 to start a fake Langfuse server (scripts/fake_langfuse.py) and point the profile's langfuse.json at it, to try
#   the annotate window (ga). Its request log is $ROOT/langfuse.log.
# Set LIVE_COPY=1 to start from a sanitized COPY of the real profile's settings:
#   settings.json without secret-looking keys, your user skills, mcp.json reduced to names/flags (servers
#   point at nothing), a fixture package and fixture memory. No auth, sessions or real memory are copied.
#   Re-create the copy from scratch with: scripts/live-env.sh reset
set -euo pipefail
ROOT="${LIVE_ROOT:-${XDG_CACHE_HOME:-$HOME/.cache}/creampi-live}"
PORT="${LIVE_PORT:-18779}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
cmd="${1:-run}"; shift || true

# mise shims break under the throwaway HOME (untrusted config), so use the real
# binary behind the shim, resolved with your normal environment.
PI_REAL="${LIVE_PI:-$(mise which pi 2>/dev/null || command -v pi)}"
PI_DIR="$(dirname "$PI_REAL")"

copy_profile() {
  [ -e "$ROOT/agent/.copied" ] && return 0
  python3 "$HERE/scripts/live_copy.py" "$HOME/.pi/agent" "$ROOT" "$HERE" "$PORT"
  touch "$ROOT/agent/.copied"
}
reset() { down; rm -rf "$ROOT"; }

up() {
  mkdir -p "$ROOT"/{home,agent,memory,work,config,state,cache,run}; chmod 700 "$ROOT/run"
  # the copy profile marks the fake model as a reasoning model, so Pi keeps a saved thinking level instead of clamping it to "off"
  R=""; [ "${LIVE_COPY:-0}" = 1 ] && R=',"reasoning":true'
  cat > "$ROOT/agent/models.json" <<J
{"providers":{"fake":{"baseUrl":"http://127.0.0.1:$PORT/v1","api":"openai-completions","apiKey":"fake","models":[{"id":"fake-1","name":"fake-1","contextWindow":200000,"maxTokens":1000$R}]}}}
J
  pk='[]'; [ "${LIVE_MEMORY:-0}" = 1 ] && pk='["'"$HOME"'/.pi/agent/npm/node_modules/pi-memory"]'
  # LIVE_SESSIONS=1 loads the session manager, which writes the live-session claims
  [ "${LIVE_SESSIONS:-0}" = 1 ] && pk='["'"$HOME"'/.pi/agent/npm/node_modules/@vanillagreen/pi-session-manager"]'
  # LIVE_SUBAGENTS=1 loads pi-subagents; its run state stays in $ROOT/subagents
  [ "${LIVE_SUBAGENTS:-0}" = 1 ] && pk='["'"$HOME"'/.pi/agent/npm/node_modules/pi-subagents"]'
  if [ "${LIVE_COPY:-0}" = 1 ]; then copy_profile; else
  echo '{"defaultProvider":"fake","defaultModel":"fake-1","packages":'"$pk"'}' > "$ROOT/agent/settings.json"
  fi
  
  mkdir -p "$ROOT/config/creampi"
  [ -s "$ROOT/config/creampi/config.json" ] || echo '{}' > "$ROOT/config/creampi/config.json"
  python3 - "$ROOT/config/creampi/config.json" "${LIVE_PACK:-0}" <<'P'
import json,sys
p=sys.argv[1]; d=json.load(open(p)); d.setdefault("extensions",{})["source"]="creampi" if sys.argv[2]=="1" else "pi"; json.dump(d,open(p,"w"))
P
  if ! [ -s "$ROOT/fake.pid" ] || ! kill -0 "$(cat "$ROOT/fake.pid")" 2>/dev/null; then
    mkdir -p "$ROOT/reqs"
    
    nohup python3 "$HERE/scripts/fake_llm.py" "$PORT" "$ROOT/reqs" >/dev/null 2>&1 &
    echo $! > "$ROOT/fake.pid"
  fi
  if [ "${LIVE_LANGFUSE:-0}" = 1 ]; then
    LFPORT="${LIVE_LF_PORT:-$((PORT + 1))}"
    printf '{"publicKey":"pk-lf-live","secretKey":"sk-lf-live","baseUrl":"http://127.0.0.1:%s"}' "$LFPORT" > "$ROOT/agent/langfuse.json"; chmod 600 "$ROOT/agent/langfuse.json"
    if ! [ -s "$ROOT/lf.pid" ] || ! kill -0 "$(cat "$ROOT/lf.pid")" 2>/dev/null; then
      nohup python3 "$HERE/scripts/fake_langfuse.py" "$LFPORT" "$ROOT/langfuse.log" "$ROOT/agent/sessions" >/dev/null 2>&1 &
      echo $! > "$ROOT/lf.pid"
    fi
  fi
  echo "$ROOT"
}
run() {
  up >/dev/null
  cd "$ROOT/work"
  tm=(); [ "${LIVE_TMUX:-0}" = 1 ] && tm=(TMUX="${TMUX:-}" TMUX_PANE="${TMUX_PANE:-}")
  home="$ROOT/home"; [ "${LIVE_REAL_HOME:-0}" = 1 ] && home="$HOME"
  exec env -i "${tm[@]}" PATH="$PI_DIR:$PATH" TERM="${TERM:-xterm-256color}" LANG="${LANG:-C.UTF-8}" COLORTERM="${COLORTERM:-}" \
    MISE_DATA_DIR="$HOME/.local/share/mise" MISE_STATE_DIR="$HOME/.local/state/mise" \
    MISE_CONFIG_DIR="$HOME/.config/mise" MISE_CACHE_DIR="$HOME/.cache/mise" \
    HOME="$home" XDG_CONFIG_HOME="$ROOT/config" XDG_STATE_HOME="$ROOT/state" XDG_CACHE_HOME="$ROOT/cache" \
    XDG_RUNTIME_DIR="$ROOT/run" TMPDIR="$ROOT" PI_CODING_AGENT_DIR="$ROOT/agent" PI_MEMORY_DIR="$ROOT/memory" PI_SUBAGENTS_TEMP_ROOT="$ROOT/subagents" PI_OFFLINE=1 CREAMPI_TIMING="${CREAMPI_TIMING:-}" CREAMPI_DATA="${LIVE_PACK_DIR:-$ROOT/data}" \
    "${CREAMPI_BIN:-$HERE/bin/creampi}" "$@"
}
# plain: run the real pi (not creampi) in the same throwaway profile, to see what plain Pi reads.
plain() {
  up >/dev/null
  cd "$ROOT/work"
  exec env -i PATH="$PI_DIR:$PATH" TERM="${TERM:-xterm-256color}" LANG="${LANG:-C.UTF-8}" \
    MISE_DATA_DIR="$HOME/.local/share/mise" MISE_STATE_DIR="$HOME/.local/state/mise" \
    MISE_CONFIG_DIR="$HOME/.config/mise" MISE_CACHE_DIR="$HOME/.cache/mise" \
    HOME="$ROOT/home" XDG_CONFIG_HOME="$ROOT/config" XDG_STATE_HOME="$ROOT/state" XDG_CACHE_HOME="$ROOT/cache" \
    XDG_RUNTIME_DIR="$ROOT/run" TMPDIR="$ROOT" PI_CODING_AGENT_DIR="$ROOT/agent" PI_MEMORY_DIR="$ROOT/memory" PI_OFFLINE=1 \
    "$PI_REAL" "$@"
}
down() {
  [ -s "$ROOT/fake.pid" ] && kill "$(cat "$ROOT/fake.pid")" 2>/dev/null || true; rm -f "$ROOT/fake.pid"
  [ -s "$ROOT/lf.pid" ] && kill "$(cat "$ROOT/lf.pid")" 2>/dev/null || true; rm -f "$ROOT/lf.pid"
}
case "$cmd" in up) up;; run) run "$@";; down) down;; reset) reset;; plain) plain "$@";; *) echo "usage: $0 up|run|down|reset|plain" >&2; exit 2;; esac
