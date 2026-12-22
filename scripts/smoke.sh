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

# Status hooks: init registers them, and the installed script turns a hook
# payload into the one-word status file claudio reads.
grep -q "status-hook.sh' Stop" "$SBX/home/.claude/settings.json" 2>/dev/null \
  && pass "init wires the status hooks in the sandbox settings.json" \
  || bad "init did not wire the status hooks"
out="$(run hooks status 2>&1)"
case "$out" in installed:*SessionEnd*) pass "hooks status reports installed" ;; *) bad "hooks status" "$out" ;; esac
hook="$SBX/home/.local/share/claudio/status-hook.sh"
printf '{"session_id":"smoke-session","hook_event_name":"Stop"}' | sandbox_run "$SBX" sh "$hook" Stop
[ "$(cat "$SBX/home/.cache/claudio/status/smoke-session" 2>/dev/null)" = "done" ] \
  && pass "status hook records a finished turn" || bad "status hook did not write the status file"

out="$(run statusline status 2>&1)"
case "$out" in installed:*) pass "statusline status reports installed" ;; *) bad "statusline status" "$out" ;; esac

out="$(run backend sessions 2>&1)"
[ "$out" = "claude: 3 sessions" ] && pass "backend sessions: $out" || bad "backend sessions (want 'claude: 3 sessions')" "$out"

# `claudio run` is what the terminal executes for every session. --dry-run
# must describe the launch; without it the fake claude must receive the
# resume flags, the session cwd and none of the inherited session variables.
sid=11111111-1111-4111-8111-111111111111
work="$SBX/work/acme-api"
sandbox_write_config "$SBX" ""
out="$(CLAUDECODE=1 CLAUDE_CODE_CHILD_SESSION=1 run run --dry-run --cwd "$work" --session "$sid" 2>&1)"
want="bin: $SBX/bin/claude
cwd: $work
arg: --resume
arg: $sid"
# The smoke test may itself run inside a Claude session, which adds more
# inherited variables: require the two set above, allow others.
if [ "$(head -4 <<<"$out")" = "$want" ] && grep -qx "env-removed: CLAUDECODE" <<<"$out" \
   && grep -qx "env-removed: CLAUDE_CODE_CHILD_SESSION" <<<"$out" \
   && ! grep -vqE "^(bin|cwd|arg|env-removed): " <<<"$out"; then
  pass "run --dry-run describes the launch"
else
  bad "run --dry-run" "$out"
fi

: > "$SBX/fake-claude.log"
out="$(CLAUDECODE=1 CLAUDE_CODE_CHILD_SESSION=1 run run --cwd "$work" --session "$sid" </dev/null 2>&1)"; code=$?
log="$(cat "$SBX/fake-claude.log" 2>/dev/null)"
if [ "$code" -eq 0 ] && grep -q "cwd=$work\$" <<<"$log" && grep -q "argv\[1\]=--resume" <<<"$log" \
   && grep -q "argv\[2\]=$sid" <<<"$log" && ! grep -qE "CLAUDECODE|CLAUDE_CODE_CHILD_SESSION" <<<"$log"; then
  pass "run execs claude with --resume, in the session cwd, without inherited session vars"
else
  bad "run (exit $code)" "$log $out"
fi

out="$(run run --cwd "$SBX/missing" --session "$sid" 2>&1)"; code=$?
[ "$code" -eq 1 ] && pass "run fails when the cwd does not exist" || bad "run with missing cwd exited $code" "$out"

out="$(run wm 2>&1)"; code=$?
case "$out" in "window manager: "*) [ "$code" -eq 0 ] && pass "wm reports the window manager ($(head -1 <<<"$out" | cut -d: -f2-))" || bad "wm exit $code" "$out" ;; *) bad "wm" "$out" ;; esac

# migrate: a dry run writes a plan and changes no transcript.
before_t="$(cat "$SBX"/home/.claude/projects/*/*.jsonl | sha256sum)"
out="$(run migrate --plan "$SBX/plan.txt" 2>&1)"; code=$?
after_t="$(cat "$SBX"/home/.claude/projects/*/*.jsonl | sha256sum)"
if [ "$code" -eq 0 ] && [ -s "$SBX/plan.txt" ] && grep -q "dry run, nothing was changed" <<<"$out" && [ "$before_t" = "$after_t" ]; then
  pass "migrate dry run writes a plan and leaves transcripts untouched"
else
  bad "migrate dry run (exit $code)" "$out"
fi

# Issue key in a prompt: the status hook asks claudio, which asks Claude to
# offer a title; `claudio title`, run from inside that session, sets it and
# defers the transcript write. No window manager: nothing on the desktop.
tid=77777777-7777-4777-8777-777777777777
tdir="$SBX/home/.claude/projects/-smoke-ticket"
mkdir -p "$tdir"
printf '%s\n' \
  '{"type":"user","cwd":"/smoke/ticket","sessionId":"'"$tid"'","message":{"role":"user","content":"hola"}}' \
  '{"type":"ai-title","aiTitle":"Revisar el ETL","sessionId":"'"$tid"'"}' > "$tdir/$tid.jsonl"
ln -sf "$BIN" "$SBX/bin/claudio"
nowm=(env -u I3SOCK -u SWAYSOCK -u HYPRLAND_INSTANCE_SIGNATURE -u DISPLAY -u WAYLAND_DISPLAY XDG_CURRENT_DESKTOP=)
payload='{"session_id":"'"$tid"'","transcript_path":"'"$tdir/$tid.jsonl"'","cwd":"/smoke/ticket","hook_event_name":"UserPromptSubmit","prompt":"Comenta el ticket ACME-118"}'
hook_out="$(printf '%s' "$payload" | CLAUDIO_TRY_LEVEL=1 sandbox_run "$SBX" "${nowm[@]}" sh "$REPO/internal/status/hook.sh" UserPromptSubmit)"
hook_again="$(printf '%s' "$payload" | CLAUDIO_TRY_LEVEL=1 sandbox_run "$SBX" "${nowm[@]}" sh "$REPO/internal/status/hook.sh" UserPromptSubmit)"
title_out="$(CLAUDE_CODE_SESSION_ID="$tid" CLAUDIO_TRY_LEVEL=1 sandbox_run "$SBX" "${nowm[@]}" "$BIN" title 'ACME-118 Revisar el ETL' 2>&1)"; code=$?
if grep -q "^claudio: the user's message mentions ACME-118" <<<"$hook_out" \
   && grep -q "claudio title --session $tid 'ACME-118 Revisar el ETL'" <<<"$hook_out" \
   && [ -z "$hook_again" ] \
   && [ "$(cat "$SBX/home/.cache/claudio/status/$tid" 2>/dev/null)" = working ] \
   && [ "$code" -eq 0 ] \
   && [ "$(cat "$SBX/home/.cache/claudio/title-pending/$tid" 2>/dev/null)" = "ACME-118 Revisar el ETL" ] \
   && ! grep -q custom-title "$tdir/$tid.jsonl" \
   && [ -s "$SBX/home/.cache/claudio/labels/$tid.json" ]; then
  pass "ticket in a prompt: hook asks once, claudio title defers the write and relabels"
else
  bad "ticket in a prompt (title exit $code)" "hook: ${hook_out:0:120} | again: ${hook_again:0:60} | title: $title_out"
fi

out="$(run no-such-command 2>&1)"; code=$?
[ "$code" -eq 2 ] && pass "unknown subcommand exits 2" || bad "unknown subcommand exit code $code" "$out"

# update: a bad command line is refused before any download or build.
out="$(run update --release --main 2>&1)"; code=$?
[ "$code" -eq 2 ] && [[ "$out" == *"exclude each other"* ]] \
  && pass "update refuses --release with --main, without touching the network" \
  || bad "update --release --main exit code $code" "$out"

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
