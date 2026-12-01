#!/usr/bin/env bash
# Simulates a running Claude session inside the sandbox of the last
# `make try` (level 1), so session status and notifications can be seen
# without the real claude. Run it from a second terminal while the TUI of
# `make try` is open.
#
#   scripts/try-sim.sh where     print the sandbox of the last make try
#   scripts/try-sim.sh start     a fake claude starts running in initech-web
#   scripts/try-sim.sh working   it is working            (◐)
#   scripts/try-sim.sh waiting   it asks for a permission (!)  -> notification
#   scripts/try-sim.sh done      it finishes its turn     (✓)  -> notification
#   scripts/try-sim.sh idle      the idle notice arrives
#   scripts/try-sim.sh stop      the session ends
#
# Events go through the real hook script, with the payload Claude Code
# sends. claudio picks changes up at its next refresh (5 s, or press r).

set -euo pipefail
REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/sandbox.sh
. "$REPO/scripts/sandbox.sh"

LAST="${XDG_CACHE_HOME:-$HOME/.cache}/claudio/try-last"
[ -f "$LAST" ] || { echo "try-sim: no sandbox yet; run 'make try PR=...' first" >&2; exit 2; }
# shellcheck disable=SC1090
. "$LAST"
[ -d "${SBX:-/nonexistent}" ] || { echo "try-sim: sandbox $SBX is gone; run 'make try' again" >&2; exit 2; }

SID=33333333-3333-4333-8333-333333333333      # the only session of initech-web
WORK="$SBX/work/initech-web"
HOOK="$SBX/home/.local/share/claudio/status-hook.sh"
PIDFILE="$SBX/sim.pid"

usage() { sed -n '2,17p' "$0" | sed 's/^# \{0,1\}//'; exit 2; }

running() { [ -f "$PIDFILE" ] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null; }

event() { # <hook event> <extra json fields>
  [ -x "$HOOK" ] || { echo "try-sim: run 'scripts/try-sim.sh start' first" >&2; exit 2; }
  printf '{"session_id":"%s","cwd":"%s","hook_event_name":"%s"%s}' "$SID" "$WORK" "$1" "${2:-}" \
    | sandbox_run "$SBX" sh "$HOOK" "$1"
  echo "try-sim: sent $1${2:+ $2} -> status: $(cat "$SBX/home/.cache/claudio/status/$SID" 2>/dev/null || echo '(none)')"
}

case "${1:-}" in
  where)
    echo "sandbox: $SBX"
    echo "binary:  $BIN"
    echo "status:  $SBX/home/.cache/claudio/status/"
    echo "config:  $SBX/home/.config/claudio/config.toml"
    running && echo "simulated session: running (pid $(cat "$PIDFILE"))" || echo "simulated session: not running"
    ;;
  start)
    if running; then echo "try-sim: already running (pid $(cat "$PIDFILE"))"; exit 0; fi
    sandbox_run "$SBX" "$BIN" hooks install >/dev/null
    # A process named claude with the project as its directory is what
    # claudio looks for to mark a session live. It ends by itself after 30
    # minutes in case `stop` is forgotten.
    # Detached with every standard stream on /dev/null from the first
    # line of the subshell: a descendant that kept this script's stdout
    # would hang whoever pipes or captures the output of `start`.
    (
      exec </dev/null >/dev/null 2>&1
      cd "$WORK" || exit 1
      export CLAUDIO_FAKE_HOLD=1800 CLAUDIO_FAKE_PIDFILE="$PIDFILE"
      sandbox_run "$SBX" setsid "$SBX/bin/claude"
    ) &
    for _ in 1 2 3 4 5 6 7 8 9 10; do running && break; sleep 0.2; done
    running || { echo "try-sim: the fake claude did not start" >&2; exit 1; }
    event SessionStart ',"source":"startup"'
    echo "try-sim: fake claude running in initech-web; in claudio press r"
    ;;
  working) event UserPromptSubmit ',"prompt":"simulated"' ;;
  waiting) event Notification ',"message":"Claude needs your permission","notification_type":"permission_prompt"' ;;
  done)    event Stop ;;
  idle)    event Notification ',"notification_type":"idle_prompt"' ;;
  stop)
    if running; then
      kill "$(cat "$PIDFILE")" 2>/dev/null || true
    fi
    rm -f -- "$PIDFILE"
    [ -x "$HOOK" ] && event SessionEnd ',"reason":"prompt_input_exit"'
    echo "try-sim: session ended"
    ;;
  *) usage ;;
esac
