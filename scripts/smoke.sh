#!/usr/bin/env bash
# Binary-level smoke test. Runs a built claudio inside a throwaway HOME with
# fictional fixtures and a fake claude, and checks the behaviours that a
# package-level test cannot see: the real entrypoint, real file layout and
# the TUI starting and quitting in a pseudo-terminal.
#
#   scripts/smoke.sh <path-to-claudio-binary>
#
# Exit code 0 means every check passed. Used by CI and by `make smoke`.

set -uo pipefail

[ $# -eq 1 ] || { echo "usage: scripts/smoke.sh <binary>" >&2; exit 2; }
BIN="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
[ -x "$BIN" ] || { echo "smoke: $BIN is not executable" >&2; exit 2; }

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/sandbox.sh
. "$REPO/scripts/sandbox.sh"

REAL_HOME="$HOME"
SBX="$(sandbox_create)"
sandbox_seed_fixtures "$SBX"
trap 'rm -rf "$SBX"' EXIT

fail=0
pass() { printf '  ok    %s\n' "$1"; }
bad()  { printf '  FAIL  %s\n' "$1"; [ -n "${2:-}" ] && printf '        %s\n' "$2"; fail=1; }
run()  { CLAUDIO_TRY_LEVEL=1 sandbox_run "$SBX" "$BIN" "$@"; }

# Fingerprint of the real files claudio is able to write. Compared at the
# end: the smoke test must leave them untouched.
fingerprint() {
  for f in "$REAL_HOME/.claude/settings.json" "$REAL_HOME/.config/claudio/config.toml" \
           "$REAL_HOME/.config/claudio/projects.toml"; do
    if [ -f "$f" ]; then sha256sum "$f"; else echo "absent $f"; fi
  done
}
before="$(fingerprint)"

echo "smoke: $BIN"

out="$(run version 2>&1)"
case "$out" in
  "claudio "*"(try level 1)") pass "version: $out" ;;
  *) bad "version" "$out" ;;
esac
case "$out" in "claudio dev"*) bad "version is unstamped (build with make build)" ;; esac

out="$(run init 2>&1)" && [ -f "$SBX/home/.config/claudio/config.toml" ] \
  && pass "init writes config.toml in the sandbox" || bad "init" "$out"

grep -q "statusline.sh" "$SBX/home/.claude/settings.json" 2>/dev/null \
  && pass "init wires the statusline in the sandbox settings.json" \
  || bad "init did not wire the statusline"

out="$(run statusline status 2>&1)"
case "$out" in installed:*) pass "statusline status reports installed" ;; *) bad "statusline status" "$out" ;; esac

out="$(run backend sessions 2>&1)"
[ "$out" = "claude: 3 sessions" ] && pass "backend sessions: $out" || bad "backend sessions (want 'claude: 3 sessions')" "$out"

out="$(run no-such-command 2>&1)"; code=$?
[ "$code" -eq 2 ] && pass "unknown subcommand exits 2" || bad "unknown subcommand exit code $code" "$out"

# TUI: start in a pseudo-terminal, wait until the fixture project is on
# screen, type :q and expect a clean exit. See scripts/tui-drive.py.
if command -v python3 >/dev/null 2>&1; then
  tui_log="$SBX/tui.out"
  CLAUDIO_TRY_LEVEL=1 sandbox_run "$SBX" python3 "$REPO/scripts/tui-drive.py" "$BIN" \
    --expect "acme-api" --keys ':q\r' --timeout 20 > "$tui_log" 2>&1
  code=$?
  if grep -qE "panic:|goroutine [0-9]+ \[" "$tui_log"; then
    bad "TUI panicked" "$(grep -m1 -E 'panic:' "$tui_log")"
  elif [ "$code" -eq 125 ]; then
    bad "TUI did not render the fixture project 'acme-api'"
  elif [ "$code" -eq 124 ]; then
    bad "TUI did not quit on :q within 20 s"
  elif [ "$code" -ne 0 ]; then
    bad "TUI exit code $code"
  else
    pass "TUI starts, renders the fixtures and quits on :q"
  fi
else
  bad "python3 not found; cannot test the TUI"
fi

after="$(fingerprint)"
[ "$before" = "$after" ] && pass "real settings.json and claudio config untouched" \
  || bad "REAL FILES CHANGED during the smoke test" "$(diff <(echo "$before") <(echo "$after"))"

if [ "$fail" -eq 0 ]; then echo "smoke: PASS"; else echo "smoke: FAIL"; fi
exit "$fail"
