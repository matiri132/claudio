# Changelog

All notable changes to **claudio** are tracked here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and the project will adhere to [Semantic Versioning](https://semver.org/spec/v2.0.0.html)
once tagged releases start. Until then everything lives under `[Unreleased]`.

## [Unreleased]

### Changed

- **`:new` is now level-aware.** The disambiguation step (`[s]`ession
  vs `[p]`roject) only appears when `:new` is invoked from the
  project list (`:sessions`) where both intents are plausible. Once
  the user has drilled into a project (detail view, listing its
  sessions), the intent is unambiguous — `:new` skips step 0 and
  drops straight into the optional-task prompt of the session flow,
  with the current project's cwd as the implicit target. The "ask
  s/p" surface only exists at the level where it adds value.
  - From `:sessions` with cursor on a project → `[s] session • [p] project • [esc]`.
  - From inside a project's session list → directly into "Task for
    \"<project>\" (optional, ↵ blank to skip)".
  - From a user-group cursor or empty view → straight to the project
    wizard (no step 0; project creation is the only option).
  - `:new <name>` inline → straight to project wizard (the typed name
    signals intent).

- **`:new` wizard rebuilt as explicit 3-step flow.** Before: a single
  prompt that wasn't clearly asking for a name, then `/init` got
  fired with no context. Now:
  - **[1/3] Project name** — explicit `[1/3] Project name (under <base>): _`
    prompt so it's obvious what the input is for.
  - **[2/3] Location** — confirm the resolved target dir with `[y]`
    (or `[n]` to open the picker, `Ctrl+D` to override the base
    while still typing).
  - **[3/3] Description** — typed text that becomes the argument of
    `/init`. Refuses to advance on empty input — `/init` no longer
    runs blank under any path. Backspace on empty pops back to step 2
    so the user can re-confirm the location without re-typing.
  - When `:new` is invoked with no cursor context, the base falls
    back to the configured default instead of erroring. New
    `[new] default_base = "~/git"` setting in
    `~/.config/claudio/config.toml` (defaults to `~/`). Future
    templates will plug into the same `[new]` section.
  - The picker-return path (`n` in step 2 → pick a base → confirm
    that base) now lands back on step 2 with the freshly picked
    base, instead of dropping the user into step 1 with the name
    buffer still populated.

### Added

- **`:roadmap` interactive view of BACKLOG.md.** Opens an in-TUI
  reader of the canonical backlog file (resolved via
  `$CLAUDIO_BACKLOG`, `./BACKLOG.md`, the binary's sibling, or
  `/usr/share/claudio/BACKLOG.md` in that order). Each item is
  presented with section + title + body; the cursor moves with
  `j/k/↑/↓`. Three persistent affordances:
  - `+` — upvote (increments the counter; flagged + most-voted
    items float to the top automatically).
  - `-` — downvote (clamped at zero).
  - `f` — toggle flag (⚑ glyph; flagged items stick to the top).
  - `r` — reload BACKLOG.md from disk (picks up external edits).
  - `esc / h` — back to the projects view.
  - State is keyed by a SHA-256 hash of the item title so it
    survives reorderings of BACKLOG.md, and persists in a new
    `[roadmap.<hash>]` section of
    `~/.config/claudio/projects.toml`.
  - Parser handles `- **Bold title** — body` and `` - `code` — body ``
    canonical forms used by BACKLOG.md, plus plain bullets as
    fallback. Continuation lines (2-space indent) are joined into the
    body field.
- **Tab-completion for `:consolidate`** — pressing Tab after typing
  `:consolidate` (with no arg) fills in the cursor project's parent
  directory. Cursor on `~/git/emilabs/miproyecto` + `:consolidate`
  + Tab → `:consolidate ~/git/emilabs`. Only fires when the arg slot
  is empty so a user-typed target is never overridden.
- **`:consolidate <target-cwd>`** — merge the project under the cursor
  into another cwd, typically the parent dir when two auto-detected
  entries in `~/.claude/projects/` are the same logical project at
  different sub-paths (e.g. `~/git/foo/sub-a` and `~/git/foo/sub-b`
  both belong under `~/git/foo`). Moves every session's JSONL,
  rewrites the `cwd` field in each transcript entry to the target,
  and removes the source project dir if it ends up empty. Target
  supports `~/` expansion and relative paths (`..`, `../parent`)
  resolved against the source group's cwd. Refuses to run while the
  source project has live sessions. Confirmation card before
  execution.
- **`:move-to <target-cwd>`** (alias `:moveto`, `:mt`) — inline form
  of `:move` that skips the filesystem browser. Validates the typed
  target and jumps straight to the move-confirm card. Same execution
  path as `:move` so the destructive operation goes through the same
  per-line cwd rewrite + relocate.
- **Backend abstraction layer (R1+R2)** — first stage of the
  multi-backend refactor. Introduces `internal/backend/` with a
  `Backend` interface (Name, DisplayName, Detect, ListSessions,
  ParseSession, Watch, Spawn) and three optional capability
  interfaces (`LiveDetector`, `TelemetryProvider`, `Mover`) that
  callers type-assert before invoking. A `Registry` collects
  backends at startup. `internal/backend/claude/` implements the
  full contract as a non-invasive wrapper around the existing
  `claudefs` / `statusline` / `procs` / `mover` / `terminal`
  packages — no file moves, no behavior change, the wrapper just
  delegates. `domain.SessionSummary` gains a `Backend` field so
  multi-source views can tell sessions apart. Smoke-test surface:
  `claudio backend list` and `claudio backend sessions`. Foundation
  for R3 (TUI consumes Registry) and beyond.

### Changed

- **Rate-limit gauges (5h / 7d): single source of truth.** Previously
  claudio had two paths — real data from Claude's statusline cache when
  fresh (<30 min) and an `~est` fallback that summed JSONL token totals
  against a configured cap. The fallback double-counted cache reads vs.
  fresh input and could produce nonsense like 1329% under heavy
  session aggregation. The fallback is gone. Now the banner reads
  exclusively from the statusline JSON of the most-recently-opened
  session and keeps showing that value until Claude writes a newer
  one. When the cache mtime is older than 5 minutes both lines render
  in gray (color 244) so the user knows the value is stale; when no
  cache exists at all the lines show `(—)` instead of disappearing.
  The reset countdown (`in 4h32m`) is suppressed automatically when
  the reset timestamp is already in the past.

### Added

- **Starred sessions** ★. Mark any session with `s` (in detail or
  describe-session view) and it pops out into a gold-bordered "Starred"
  panel above the body in any listing view (groups / detail / trash).
  Numbered hotkeys `1`–`9` resume the top 9 starred sessions (sorted by
  most recent activity); `Shift+1`–`Shift+9` unstar them in place. The
  panel can be hidden with `:starred` — while hidden, a `★: N` chip on
  the status bar surfaces the count. Persists in
  `~/.config/claudio/projects.toml` (new `[sessions."<uuid>"]` rows
  plus a `[ui]` section for the hide bit) so stars and panel
  visibility survive restarts.
- **Rate-limit reset countdowns** next to the 5h / 7d gauges in the Claude
  banner box (`Used 5h: (2%) in 4h32m`). Reads the `resets_at` Unix
  timestamps Claude already includes in its status-line JSON; renders as
  `2d22h` / `4h32m` / `45m` depending on the time remaining. Only shows in
  real-data mode (statusline cache fresh < 30min); estimate mode skips
  the countdown because we don't know when each window started.
- **`internal/statusline` package** with an embedded bash script that
  hooks into Claude's `statusLine.command`, persists the per-session JSON
  to `~/.cache/claudio/sessions/<session_id>.json`, and renders the usual
  folder / branch / model / context% / rate-limits line so Claude's UI
  doesn't regress.
- **`claudio statusline install / uninstall / status`** subcommands. Install
  is idempotent and runs automatically as part of `claudio init`. Uninstall
  restores the previous `statusLine` value via a backup in
  `~/.config/claudio/statusline-backup.json`.
- **Real rate-limit and context percentages** in the banner (5h, 7d) and
  in the detail table (per-session CTX column), read from the statusline
  cache. Color-coded by severity: green < 50, yellow 50-80, red >= 80.
- **`:move` command + `internal/mover` package**: relocates a session
  JSONL to a new working directory, rewriting every embedded `cwd` field
  in the transcript. Interactive directory picker with `j/k` to navigate,
  `l/Enter` to drill in, `h/Backspace` to go up, `c` to create a folder,
  `Enter` on `[ use this directory ]` to confirm, `Esc` to cancel.
  Hidden directories filtered out by default. Refuses to move live sessions.
- **User-defined groups (`:group create/add/rm/delete`)** persisted to
  `~/.config/claudio/projects.toml`. Visible in `:sessions` as expandable
  containers with `▼/▶` glyphs; default state is collapsed. Members are
  fully indented under their parent group. Auto-groups can belong to
  multiple user-groups (multi-tag model). `:group delete` shows a
  confirm modal listing each member's post-delete destination
  (`→ root` or `→ other-group`). Tab autocompletes existing group names.
- **`:rename <name>` command** for cosmetic project renames, stored in
  `~/.config/claudio/projects.toml`. `:rename ""` clears the override.
  Describe panel shows both the override and the auto-detected name.
- **`:delete` + `:trash` with restore**: sessions move to
  `~/.cache/claudio/trash/<uuid>/` as `transcript.jsonl.gz` plus a
  `meta.json` sidecar. `:trash` lists deleted sessions with a confirm-
  restore flow. Refuses to delete live sessions; refuses to restore over
  an existing file. Two-step modal confirmations (`y`/`n`).
- **K9s-style banner**: three rounded-border boxes (Claude metrics /
  Cheatsheet / claudio ASCII logo) above the main table. Adapts
  proportionally to the terminal width (30/40/30 split) and hides cleanly
  when the viewport is too narrow (<100 cols) or too short (<24 rows).
- **Body box** around the main table with a normal border that stretches
  to the full terminal width when the table fits, or hugs its natural
  content (and lets per-line clipping handle overflow) when it doesn't.
- **Responsive table columns**: `scaleCols` distributes surplus space to
  designated flexible columns (PROJECT, WORKING DIR, TITLE) and shrinks
  them down to per-column minimums when the terminal is narrow. Numeric
  and fixed-glyph columns stay constant. Columns recompute on every
  WindowSizeMsg so resizing is live.
- **Toast/spinner status bar**: permanent counts (groups / sessions /
  live) plus a color-coded transient toast above (red errors 7s,
  yellow warnings 5s, dim info 3s). Braille spinner at the right end
  while a refresh / spawn / delete / restore / move is in flight.
- **`?` key** opens a help card listing every command and keybinding;
  `Esc` returns to the previous mode.
- **Vim navigation**: `h j k l` mirror `← ↓ ↑ →`. Arrow keys still work.
- **Per-line clip at App.View** using `ansi.Truncate` so narrow terminals
  truncate horizontally instead of wrapping table rows to multiple lines.
- **Command mode (`:`)** k9s-style with Tab autocomplete for group names,
  multi-word argument support (`:rename Yalo Migration`), and a cursor-
  preserving prompt that lives in the footer.
- **Live session detection via `/proc`**: identifies running `claude`
  processes by `/proc/<pid>/comm` (with cmdline fallback) and reads each
  one's working directory. Sessions whose recorded cwd matches a live
  process are flagged in the UI; resume / delete / move are refused on
  them. Linux-only.
- **Hierarchical project grouping**: sessions cluster under the
  shallowest ancestor that is itself a session path, stopping at
  `$HOME`. Groups with live sessions float to the top.
- **JSONL parser** in `internal/claudefs` streams transcripts to produce
  a `SessionSummary` per file. Extracts the canonical `cwd` from the
  JSONL entries themselves (rather than relying on the lossy dir-name
  decoder), and filters `<synthetic>` model markers so the displayed
  model reflects the real one the user worked with.
- **TOML config and cross-distro terminal launcher**: detects installed
  terminal from `$CLAUDIO_TERMINAL → $TERM_PROGRAM → $PATH` probe order.
  Built-in registry covers kitty / alacritty / wezterm / ghostty / foot /
  konsole / gnome-terminal / xfce4-terminal / terminator / tilix / urxvt
  / xterm / st. Per-spawn log at `~/.cache/claudio/last-spawn.log`.
- **MIT LICENSE** and **README.md** with install steps, command and
  keybinding reference, config schemas, architecture sketch, and honest
  caveats.
- **AUR PKGBUILD** (`packaging/aur/claudio-git/PKGBUILD`) for installation
  via `yay -S claudio-git`. Builds latest `main` on each install, version
  derived from `git rev-list --count + short hash`.

### Notes

- Module path is `github.com/matiri132/claudio`; the public GitHub repo will
  live at the same path.
- Linux only. Live detection uses `/proc`; the terminal launcher targets
  X11/Wayland desktops.
- Real rate-limit numbers require a Claude.ai Pro/Max subscription. On
  API-key plans the `rate_limits` field is absent from Claude's JSON and
  claudio falls back to a JSONL-aggregate estimate tagged `~est`.

## [0.1.0] - TBD

First tagged public release. Everything from `[Unreleased]` lands here.
