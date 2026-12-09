#!/bin/sh
# claudio status hook — owned by claudio (do not edit by hand).
# Claude Code runs it on session events (see `claudio hooks status`). It
# records what the session is doing in
#   ${XDG_CACHE_HOME:-~/.cache}/claudio/status/<session_id>
# as a single word, so claudio can show working / waiting / done per session.
#
# It must stay fast and silent: it runs after every tool call, and anything
# it prints on SessionStart or UserPromptSubmit is added to Claude's
# context. It always exits 0 so it can never block a session.
#
# The one thing it prints: when a prompt holds something shaped like an
# issue key, `claudio hook ticket` may answer with a request for Claude to
# offer the user a session title with that key. Only an answer that starts
# with "claudio:" is passed on; an old claudio without the command, or any
# error, prints nothing.

event="$1"
payload=$(cat)

sid=$(printf '%s' "$payload" | sed -n 's/.*"session_id"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)
case "$sid" in
  ''|*/*|.*) exit 0 ;;   # no id, or something that is not a plain file name
esac

dir="${XDG_CACHE_HOME:-$HOME/.cache}/claudio/status"
file="$dir/$sid"
mkdir -p "$dir" 2>/dev/null || exit 0

put() { printf '%s\n' "$1" > "$file.tmp.$$" 2>/dev/null && mv -f "$file.tmp.$$" "$file" 2>/dev/null; }

case "$event" in
  SessionStart)     put idle ;;
  UserPromptSubmit)
    put working
    case "$payload" in
      *[A-Z][A-Z]*-[0-9]*)
        bin=$(command -v claudio 2>/dev/null) || exit 0
        out=$(printf '%s' "$payload" | "$bin" hook ticket 2>/dev/null) || exit 0
        case "$out" in "claudio: "*) printf '%s\n' "$out" ;; esac ;;
    esac ;;
  PostToolUse)      put working ;;
  Stop)             put done ;;
  SessionEnd)       rm -f "$file" 2>/dev/null ;;
  Notification)
    case "$payload" in
      *'"permission_prompt"'*|*'"elicitation_dialog"'*|*'"elicitation_url_dialog"'*|*'"agent_needs_input"'*)
        put waiting ;;
      *'"idle_prompt"'*)
        # Stop does not fire when the user interrupts a turn, which would
        # leave the session "working" forever. The idle notification is the
        # signal that nothing is running; a finished turn stays "done".
        if [ "$(cat "$file" 2>/dev/null)" = working ]; then put idle; fi ;;
    esac ;;
esac
exit 0
