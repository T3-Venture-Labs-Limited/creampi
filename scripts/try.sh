#!/usr/bin/env bash
# One command to try creampi as it is in this checkout, in a throwaway profile: nothing of yours is touched (not your Pi profile, your
# sessions, your creampi install or its settings). It builds creampi, starts a fake model and a fake Langfuse server, and runs
# creampi against them. What to type is printed first.
#
#   scripts/try.sh            build, then run
#   scripts/try.sh --reset    start from a fresh profile
#   scripts/try.sh --help     only print what to type (creampi's screen hides it once it runs)
set -euo pipefail
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$HERE"
export LIVE_LANGFUSE=1
ROOT="${LIVE_ROOT:-${XDG_CACHE_HOME:-$HOME/.cache}/creampi-live}"

cheat() {
cat <<TXT

  creampi is about to start in a throwaway profile ($ROOT). The model is fake: it answers "ok",
  and "CALL SAY words;;tool {json}" makes it write words and then call tools.

  Type these in the prompt, one at a time:
    CALL SAY I will check the files first.;;bash {"command":"echo one"};;bash {"command":"echo two"}
        (do it twice, then press tab to move to the chat)
  Then:
    J  then  space       the finished turn is one line ("2 tools · 1 note"); space opens it: the note sits behind a ›
    gg  ]  )  }  [  {    jump: prompt/answer, any text, prompt   (v then ] extends a selection)
    gO  then  n          the outline of the conversation; n adds the notes; enter goes there
    ga                   annotate that turn's trace on a fake Langfuse: enter on quality (1-5) or pass_fail, add a comment,
                         save, save again (one score, not two), esc; the turn's closing line shows ✎ 1. Skip "o": it
                         would open a page in your browser that does not exist here.
    /context             a "Section creampi" row: the note the agent is given about creampi
    /skills              the creampi skill (o switches it off for the session; u and p say why they do nothing)
    /health  /problems  /outline  /annotate
  In another terminal, watch what creampi asks the fake Langfuse (nothing until you press ga):
    tail -f $ROOT/langfuse.log
  Do not confirm "/update pi" here: this profile runs your real Pi, and it would update it.

TXT
}

if [ "${1:-}" = "--help" ] || [ "${1:-}" = "-h" ]; then cheat; exit 0; fi
[ "${1:-}" = "--reset" ] && scripts/live-env.sh reset
mise exec -- make build
scripts/live-env.sh up >/dev/null
cheat
read -r -p "press enter to start (ctrl+c quits) " _
scripts/live-env.sh run || true
scripts/live-env.sh down
echo "creampi stopped. The throwaway profile stays in $ROOT (scripts/try.sh --reset starts clean)."
