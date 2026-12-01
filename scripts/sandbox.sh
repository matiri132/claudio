#!/usr/bin/env bash
# Shared by try.sh and smoke.sh. Builds a throwaway HOME so a claudio binary
# under test cannot read or write the real ~/.claude, ~/.config/claudio or
# ~/.cache/claudio. Source it, then call sandbox_create / sandbox_seed_*.

SCRIPTS_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# sandbox_create — makes the directory tree and prints its path.
sandbox_create() {
  local dir
  dir="$(mktemp -d "${TMPDIR:-/tmp}/claudio-try-XXXXXX")"
  mkdir -p "$dir/home/.claude/projects" "$dir/home/.config/claudio" \
           "$dir/home/.cache" "$dir/home/.local/share" "$dir/bin" "$dir/work"
  install -m 0755 "$SCRIPTS_DIR/fake-claude.sh" "$dir/bin/claude"
  printf '%s\n' "$dir"
}

# sandbox_env <dir> — prints the env assignments that isolate a process.
# CLAUDIO_* and CLAUDE_SETTINGS overrides are cleared by sandbox_run on
# purpose: an inherited CLAUDIO_PROJECTS_ROOT, CLAUDIO_CONFIG or
# CLAUDE_SETTINGS would point back at real data.
sandbox_env() {
  local dir="$1"
  printf '%s\n' \
    "HOME=$dir/home" \
    "XDG_CONFIG_HOME=$dir/home/.config" \
    "XDG_CACHE_HOME=$dir/home/.cache" \
    "XDG_DATA_HOME=$dir/home/.local/share" \
    "PATH=$dir/bin:$PATH" \
    "CLAUDIO_FAKE_LOG=$dir/fake-claude.log"
}

# sandbox_run <dir> <cmd...> — runs cmd inside the sandbox.
sandbox_run() {
  local dir="$1"
  shift
  local -a assigns
  mapfile -t assigns < <(sandbox_env "$dir")
  env -u CLAUDIO_CONFIG -u CLAUDIO_PROJECTS_ROOT -u CLAUDIO_BACKLOG -u CLAUDIO_TERMINAL -u CLAUDE_SETTINGS \
    "${assigns[@]}" "$@"
}

# sandbox_write_config <dir> [terminal] — config.toml pointing at the fake
# claude by absolute path, so it is used even when the terminal emulator
# does not inherit the sandbox PATH.
sandbox_write_config() {
  local dir="$1" term="${2:-}"
  cat > "$dir/home/.config/claudio/config.toml" <<EOF
[terminal]
  name = "$term"

[claude]
  bin = "$dir/bin/claude"

[new]
  default_base = "$dir/work"
EOF
}

# sandbox_seed_fixtures <dir> — two fictional projects with three sessions.
# The cwd of every session lives inside the sandbox so resume and :move
# operate on directories that exist. All names are made up.
sandbox_seed_fixtures() {
  local dir="$1"
  local root="$dir/home/.claude/projects"
  _seed_session "$dir" "$root" acme-api  11111111-1111-4111-8111-111111111111 "ACME-118 nightly ETL retries" 3
  _seed_session "$dir" "$root" acme-api  22222222-2222-4222-8222-222222222222 "ACME-121 rotate certificates" 1
  _seed_session "$dir" "$root" initech-web 33333333-3333-4333-8333-333333333333 "landing page copy" 2
}

_seed_session() {
  local dir="$1" root="$2" proj="$3" id="$4" title="$5" turns="$6"
  local cwd="$dir/work/$proj"
  local bucket ts file n
  mkdir -p "$cwd"
  bucket="$root/${cwd//\//-}"
  mkdir -p "$bucket"
  file="$bucket/$id.jsonl"
  ts="$(date -u '+%Y-%m-%dT%H:%M:%S.000Z')"
  : > "$file"
  for n in $(seq 1 "$turns"); do
    printf '{"type":"user","sessionId":"%s","cwd":"%s","timestamp":"%s","message":{"role":"user","content":"request %d"}}\n' \
      "$id" "$cwd" "$ts" "$n" >> "$file"
    printf '{"type":"assistant","sessionId":"%s","cwd":"%s","timestamp":"%s","message":{"id":"msg_%s_%d","role":"assistant","model":"claude-fable-5-2","usage":{"input_tokens":1200,"output_tokens":300,"cache_read_input_tokens":8000,"cache_creation_input_tokens":500}}}\n' \
      "$id" "$cwd" "$ts" "${id:0:8}" "$n" >> "$file"
  done
  printf '{"type":"ai-title","sessionId":"%s","aiTitle":"%s"}\n' "$id" "$title" >> "$file"
}

# sandbox_seed_copy <dir> — snapshot of the real data, for level 2.
# The originals are only read.
sandbox_seed_copy() {
  local dir="$1" real_home="$2"
  if [ -d "$real_home/.claude/projects" ]; then
    cp -a "$real_home/.claude/projects/." "$dir/home/.claude/projects/"
  fi
  if [ -d "$real_home/.config/claudio" ]; then
    cp -a "$real_home/.config/claudio/." "$dir/home/.config/claudio/"
  fi
}
