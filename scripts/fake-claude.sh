#!/usr/bin/env bash
# Stand-in for the `claude` CLI, used by scripts/try.sh and scripts/smoke.sh.
# It never calls a model. It records how claudio invoked it so a reviewer can
# check the arguments and environment a real session would have received.
#
# Log: $CLAUDIO_FAKE_LOG (default: $HOME/fake-claude.log)

set -u
log="${CLAUDIO_FAKE_LOG:-$HOME/fake-claude.log}"

if [ "${1:-}" = "--version" ]; then
  echo "0.0.0 (fake claude)"
  exit 0
fi

{
  printf '[%s] cwd=%s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$PWD"
  i=0
  for a in "$@"; do
    i=$((i + 1))
    printf '  argv[%d]=%s\n' "$i" "$a"
  done
  # Only names, never values: the log may be pasted into a PR.
  printf '  env=%s\n' "$(env | cut -d= -f1 | grep -E '^(CLAUDE|CLAUDIO|AWS_PROFILE$)' | sort | tr '\n' ' ')"
} >> "$log"

if [ -t 0 ]; then
  echo "fake claude — no model is called."
  echo "cwd:  $PWD"
  echo "args: $*"
  echo "log:  $log"
  printf 'press Enter to exit... '
  read -r _
fi
exit "${CLAUDIO_FAKE_EXIT:-0}"
