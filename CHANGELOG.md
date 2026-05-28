# Changelog

All notable changes to **claudio** are tracked here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and the project will adhere to [Semantic Versioning](https://semver.org/spec/v2.0.0.html)
once tagged releases start. Until then everything lives under `[Unreleased]`.

## [Unreleased]

### Added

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
