#!/usr/bin/env bash
# Run the claudio binary of a pull request without replacing the installed
# one and, by default, without touching real data.
#
#   scripts/try.sh <PR number|branch|local> [level] [-- claudio args...]
#
# Levels:
#   1  throwaway HOME + fictional fixtures + fake claude   (default)
#   2  throwaway HOME + a copy of the real data + fake claude
#   3  real HOME and real claude; files claudio writes are backed up first
#      and diffed on exit. Transcripts are NOT backed up.
#
# The binary is stored in $XDG_CACHE_HOME/claudio/pr/<PR>/claudio (outside
# the config dir, which level 2 copies and level 3 backs up) and is
# never copied to ~/.local/bin.

set -euo pipefail

usage() { sed -n '2,16p' "$0" | sed 's/^# \{0,1\}//'; exit 2; }

[ $# -ge 1 ] || usage
PR="$1"; shift
LEVEL=1
if [ $# -ge 1 ] && [ "$1" != "--" ]; then LEVEL="$1"; shift; fi
[ "${1:-}" = "--" ] && shift
case "$LEVEL" in 1|2|3) ;; *) echo "try: level must be 1, 2 or 3" >&2; exit 2 ;; esac

REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=scripts/sandbox.sh
. "$REPO/scripts/sandbox.sh"

REAL_HOME="$HOME"
STORE="${XDG_CACHE_HOME:-$REAL_HOME/.cache}/claudio/pr/${PR//\//-}"
BIN="$STORE/claudio"
mkdir -p "$STORE"

build_at() { # <srcdir> <version>
  (cd "$1" && go build -ldflags "-X main.version=$2" -o "$BIN" ./cmd/claudio)
}

fetch_binary() {
  if [ "$PR" = "local" ]; then
    local v
    v="local-$(git -C "$REPO" rev-parse --short HEAD)"
    git -C "$REPO" diff --quiet HEAD -- 2>/dev/null || v="$v-dirty"
    build_at "$REPO" "$v"
    return
  fi
  # Anything that is not a number is a branch or ref on origin, so a branch
  # can be tried before its pull request exists.
  case "$PR" in
    *[!0-9]*)
      local wt sha
      git -C "$REPO" fetch --quiet origin "$PR"
      sha="$(git -C "$REPO" rev-parse --short FETCH_HEAD)"
      wt="$(mktemp -d)"
      git -C "$REPO" worktree add --quiet --detach "$wt" FETCH_HEAD
      build_at "$wt" "${PR//\//-}-$sha" || { git -C "$REPO" worktree remove --force "$wt"; exit 1; }
      git -C "$REPO" worktree remove --force "$wt"
      return
      ;;
  esac

  # Preferred: the exact artifact CI built and smoke-tested for this PR.
  if command -v gh >/dev/null 2>&1; then
    local sha run tmp
    sha="$(cd "$REPO" && gh pr view "$PR" --json headRefOid -q .headRefOid 2>/dev/null || true)"
    if [ -n "$sha" ]; then
      run="$(cd "$REPO" && gh run list --commit "$sha" --workflow ci.yml --status success \
              --json databaseId -q '.[0].databaseId' 2>/dev/null || true)"
      if [ -n "$run" ]; then
        tmp="$(mktemp -d)"
        if (cd "$REPO" && gh run download "$run" --name "claudio-pr$PR" --dir "$tmp") 2>/dev/null \
           && [ -f "$tmp/claudio" ]; then
          install -m 0755 "$tmp/claudio" "$BIN"
          rm -rf "$tmp"
          echo "try: using CI artifact of run $run"
          return
        fi
        rm -rf "$tmp"
      fi
    fi
  fi

  # Fallback: build the PR head in a temporary worktree.
  echo "try: no CI artifact found, building PR #$PR from source"
  local wt sha
  git -C "$REPO" fetch --quiet origin "pull/$PR/head"
  sha="$(git -C "$REPO" rev-parse --short FETCH_HEAD)"
  wt="$(mktemp -d)"
  git -C "$REPO" worktree add --quiet --detach "$wt" FETCH_HEAD
  build_at "$wt" "pr$PR-$sha" || { git -C "$REPO" worktree remove --force "$wt"; exit 1; }
  git -C "$REPO" worktree remove --force "$wt"
}

fetch_binary
echo "try: binary  $BIN"

if [ "$LEVEL" = "3" ]; then
  stamp="$(date '+%Y%m%d-%H%M%S')"
  backup="${XDG_CACHE_HOME:-$REAL_HOME/.cache}/claudio/try-backup/$stamp"
  mkdir -p "$backup"
  watched=("$REAL_HOME/.claude/settings.json" "${XDG_CONFIG_HOME:-$REAL_HOME/.config}/claudio")
  for w in "${watched[@]}"; do
    [ -e "$w" ] && cp -a "$w" "$backup/"
  done
  echo "try: version $(CLAUDIO_TRY_LEVEL=3 "$BIN" version)"
  echo "try: REAL data and REAL claude. Backup: $backup"
  echo "try: transcripts under ~/.claude/projects are not backed up."
  printf 'try: continue? [y/N] '
  read -r ans
  [ "$ans" = "y" ] || { echo "try: aborted"; exit 1; }

  set +e
  CLAUDIO_TRY_LEVEL=3 "$BIN" "$@"
  code=$?
  set -e

  changed=0
  for w in "${watched[@]}"; do
    b="$backup/$(basename "$w")"
    if [ -e "$b" ] || [ -e "$w" ]; then
      if ! diff -ruN "$b" "$w" > "$backup/$(basename "$w").diff" 2>&1; then
        changed=1
        echo "try: CHANGED $w"
        cat "$backup/$(basename "$w").diff"
        echo "try: restore with: rm -rf '$w' && cp -a '$b' '$w'"
      fi
    fi
  done
  [ "$changed" = "0" ] && echo "try: no change in settings.json or the claudio config dir"
  exit "$code"
fi

SBX="$(sandbox_create)"
term=""
if [ -f "${XDG_CONFIG_HOME:-$REAL_HOME/.config}/claudio/config.toml" ]; then
  term="$(sed -n 's/^ *name *= *"\(.*\)" *$/\1/p' "${XDG_CONFIG_HOME:-$REAL_HOME/.config}/claudio/config.toml" | head -1)"
fi

if [ "$LEVEL" = "1" ]; then
  sandbox_seed_fixtures "$SBX"
else
  echo "try: copying real data into the sandbox (originals are only read)"
  sandbox_seed_copy "$SBX" "$REAL_HOME"
fi
# Written after the copy so level 2 also points at the fake claude.
sandbox_write_config "$SBX" "$term"

echo "try: version $(CLAUDIO_TRY_LEVEL=$LEVEL sandbox_run "$SBX" "$BIN" version)"
echo "try: sandbox $SBX"
echo "try: fake claude log $SBX/fake-claude.log"

# Remember this run so scripts/try-sim.sh (and you) can find the sandbox
# while the TUI covers the screen: `scripts/try-sim.sh where`.
LAST="${XDG_CACHE_HOME:-$REAL_HOME/.cache}/claudio/try-last"
mkdir -p "$(dirname "$LAST")"
printf 'SBX=%q\nBIN=%q\nLEVEL=%q\n' "$SBX" "$BIN" "$LEVEL" > "$LAST"

# The TUI takes over the screen and hides the lines above. Give the reader
# a moment when nothing else was asked for and a person is watching.
if [ $# -eq 0 ] && [ -t 0 ] && [ -t 1 ]; then
  echo
  echo "try: from another terminal, 'scripts/try-sim.sh' simulates a running session in this sandbox"
  printf 'try: press Enter to open claudio... '
  read -r _
fi

set +e
CLAUDIO_TRY_LEVEL="$LEVEL" sandbox_run "$SBX" "$BIN" "$@"
code=$?
set -e

echo "try: exit code $code"
if [ -s "$SBX/fake-claude.log" ]; then
  echo "try: claude invocations recorded:"
  cat "$SBX/fake-claude.log"
fi
echo "try: sandbox kept for inspection; remove with: rm -rf '$SBX'"
exit "$code"
