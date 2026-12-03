#!/usr/bin/env bash
# claudio statusline — owned by claudio (do not edit by hand).
# Persists Claude's status-line JSON input to
# ~/.cache/claudio/sessions/<session_id>.json on every render so claudio can show
# real rate-limit percentages (account-global) in its banner and real
# context-window percentages (per session) in the sessions table. Then
# renders a status line with folder / git branch / model / context% / rate
# limits.
#
# Managed by `claudio statusline install` / `claudio statusline uninstall`.
# Run `claudio statusline status` to inspect the wiring.

set -u
input=$(cat)

cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}/claudio"
mkdir -p "$cache_dir/sessions"

# session_id is per-session — write to a stable per-session path so claudio
# can look up context% by session UUID. Fall back to the global file only
# when session_id is missing (shouldn't happen for normal Claude renders).
session_id=$(printf '%s' "$input" | jq -r '.session_id // ""')
if [ -n "$session_id" ]; then
  printf '%s\n' "$input" > "$cache_dir/sessions/$session_id.json"
else
  printf '%s\n' "$input" > "$cache_dir/last-statusline.json"
fi

# Render statusline (folder + branch + model + ctx% + rate limits).
cwd=$(printf '%s' "$input" | jq -r '.workspace.current_dir // .cwd // ""')
folder=""
if [ -n "$cwd" ]; then
  folder=$(basename "$cwd")
fi

git_branch=""
if [ -n "$cwd" ]; then
  if git -C "$cwd" rev-parse --git-dir >/dev/null 2>&1; then
    git_branch=$(git -C "$cwd" symbolic-ref --short HEAD 2>/dev/null \
              || git -C "$cwd" rev-parse --short HEAD 2>/dev/null)
  fi
fi

model=$(printf '%s' "$input" | jq -r '.model.display_name // ""')
ctx_pct=$(printf '%s' "$input" | jq -r '.context_window.used_percentage // empty')
five_h=$(printf '%s' "$input" | jq -r '.rate_limits.five_hour.used_percentage // empty')
seven_d=$(printf '%s' "$input" | jq -r '.rate_limits.seven_day.used_percentage // empty')

CYAN='\033[0;36m'
YELLOW='\033[0;33m'
GREEN='\033[0;32m'
BLUE='\033[0;34m'
MAGENTA='\033[0;35m'
RESET='\033[0m'

out=""
[ -n "$folder" ]     && out="${out}$(printf "${CYAN}%s${RESET}" "$folder")"
[ -n "$git_branch" ] && out="${out} $(printf "${YELLOW}(%s)${RESET}" "$git_branch")"
[ -n "$model" ]      && out="${out} $(printf "${BLUE}[%s]${RESET}" "$model")"
if [ -n "$ctx_pct" ]; then
  out="${out} $(printf "${GREEN}ctx:%.0f%%${RESET}" "$ctx_pct")"
fi
if [ -n "$five_h" ] && [ -n "$seven_d" ]; then
  out="${out} $(printf "${MAGENTA}[5h:%.0f%% 7d:%.0f%%]${RESET}" "$five_h" "$seven_d")"
fi

# Client badge. claudio writes labels/<session id>.json (badge text and
# colours) for the sessions it knows; it goes first, in the client's colour.
badge_file="$cache_dir/labels/$session_id.json"
if [ -n "$session_id" ] && [ -f "$badge_file" ]; then
  badge=$(jq -r '.badge // ""' "$badge_file" 2>/dev/null | tr -d '\000-\037\177')
  bg=$(jq -r '.bg // ""' "$badge_file" 2>/dev/null)
  fg=$(jq -r '.fg // ""' "$badge_file" 2>/dev/null)
  hex='^#[0-9a-fA-F]{6}$'
  if [ -n "$badge" ] && [[ "$bg" =~ $hex ]] && [[ "$fg" =~ $hex ]]; then
    rgb() { printf '%d;%d;%d' "0x${1:1:2}" "0x${1:3:2}" "0x${1:5:2}"; }
    out="$(printf '\033[48;2;%sm\033[38;2;%sm\033[1m %s \033[0m' "$(rgb "$bg")" "$(rgb "$fg")" "$badge") $out"
  fi
fi

printf '%s' "$out"
