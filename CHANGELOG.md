# Changelog

All notable changes to **claudio** are tracked here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and the project will adhere to [Semantic Versioning](https://semver.org/spec/v2.0.0.html)
once tagged releases start. Until then everything lives under `[Unreleased]`.

## [Unreleased]

## [2.1.0] - 2026-12-09

Session identity: a colour per client and project on windows, lists and
the status line; tickets in titles, kept current from the prompt; a
migration for existing sessions; notifications that say where the session
is and take you there.

### Added

- Client headers. Every session window claudio opens gets a title bar in
  its client's colour, with the client in bold, the tickets and the summary
  (i3 and sway). It updates when the title, the tickets or the colour
  change, and it also appears on windows opened by claudio 2.0.
- The same client badge, in the same colour, at the start of Claude Code's
  status line, for every session claudio knows about.
- Clients come from the folder: `[clients] roots` (default
  `~/clientes/*`). Colours come from a fixed palette by name, from
  `[clients.colors]`, or from claudio.
- Project names in the project and session lists are drawn in their
  colour. Every project uses its client's colour until it is given its own.
- `:color` opens a palette picker for the project under the cursor: Enter
  for that project, `c` for its whole client, `r` back to the client's
  colour. `:color #rrggbb`, `:color client #rrggbb` and `reset` do the same
  without the picker.
- `Client` and `Colour` rows in the session describe card; the colour
  row says where it comes from.
- `[terminal] set_header = false` turns the window headers off.

- `TICKET` column in the session list: the main ticket and `+N` when the
  session has more. The `TITLE` column shows the summary alone, so it no
  longer loses its width to issue keys.
- `:ticket add KEY..`, `:ticket rm KEY..` and `:ticket main KEY` add or
  remove tickets of the session under the cursor, or make one the main
  ticket, without retyping the title. `:ticket` alone lists them. Keys can
  be typed in lower case.
- `:handoff KEY.. :: <focus>` gives the new session only those tickets;
  `:handoff :: <focus>` gives it none. Without the prefix it still inherits
  every ticket of the source session.

- Titles that follow the ticket: when you type an issue key the session's
  title does not have, Claude asks whether to add it, with a proposal
  (`ACME-118` plus the current summary). On yes it runs
  `claudio title`. Each key is asked about once per session; lists of
  keys, standards (`UTF-8`), versions (`EKS-1.29`) and lower-case words
  are ignored. `[titles] ask_on_ticket = false` turns it off.
- `claudio title [--session <id>] <title>` sets a session's title from
  the command line (from inside a Claude session, that session's), and
  redraws its window header and status line badge.

- `claudio migrate`: estimates a title with tickets for the sessions active
  in the last 14 days (`--days N`) from what they contain, and writes an
  editable plan without changing anything. `claudio migrate --apply`
  writes the titles (a running session's when it stops), updates the
  installed status line and hook scripts, and logs the previous titles.

- Notifications say where the session is: on i3 and sway the title starts
  with the workspace of the session's window, `(2) acme-api: finished`.
- Clicking a notification takes you to the session's window, switching to
  its workspace. Needs `notify-send` with `--action` and a notification
  daemon that runs the default action on click (dunst:
  `mouse_left_click = do_action, close_current`).
- `claudio wm where <id|role>` prints the workspace that holds a session
  window; `claudio wm` lists the new `workspaces` capability.

- `claudio wm`: shows the window manager claudio detected and what it can
  do. `claudio wm focus`, `snapshot` and `restore` focus a session window,
  print the layout of the workspaces holding some session windows, and
  prepare an empty workspace so those windows reopen in the same places
  and sizes (i3).
- Session windows opened in terminator carry a `WM_WINDOW_ROLE` of
  `claudio-<session id>`. A custom `[terminal] command` can use `{role}`.

### Changed

- `claudio init` updates the installed status line and status hook scripts
  to the current version instead of leaving the old ones.

- Focusing a running session matches its window by role first, which does
  not depend on the window title, and by the title marker second.

### Fixed

- Coloured text in a table cell no longer shifts the columns after it or
  cuts the selection highlight short. claudio now carries its own copy of
  the table component (`internal/tui/table`, MIT, from Bubbles v1.0.0)
  with ANSI-aware truncation.

- Sessions launched from a claudio that runs inside a Claude Code
  background session no longer register under that session's job and take
  its name. `claudio run` now also drops `CLAUDE_JOB_DIR`,
  `CLAUDE_CODE_HOST_SHORT_TEMP_DIRS` and every `CLAUDE_CODE_CHILD_*`
  variable.

- claudio recognised its own status line and status hooks only when
  `XDG_DATA_HOME` had the same value as when they were installed. From a
  shell without that variable, `claudio init` installed a second copy and
  pointed Claude at it. They are now recognised by name in any folder,
  and refreshed where they are.

## [2.0.0] - 2026-12-01

Features brought over from betools, a per-pull-request validation method
and packages for Debian and Fedora. Everything below, including the
entries that predate this release and were never tagged, ships in 2.0.0.

### Added

- `make try PR=<n> [LEVEL=1|2|3]` runs the binary of a pull request without
  replacing the installed one. Level 1 uses fictional fixtures, level 2 a
  copy of the real data, level 3 the real data with a backup and a diff on
  exit.
- `make smoke` runs binary-level checks in a throwaway `HOME`, including
  starting and quitting the TUI in a pseudo-terminal.
- CI on every pull request: build, vet, tests with the race detector, the
  smoke test and the binary uploaded as an artifact.

- `:help` opens the help card from command mode, same as `?`.

- `claudio run`: the command the terminal emulator executes for every
  session claudio opens. It builds the `claude` invocation inside the
  terminal and replaces itself with it. `--dry-run` prints the binary,
  directory, arguments and the names of the environment variables it would
  drop, without starting anything.

- Session status. Each running session shows what it is doing in the first
  column: `◐` working, `!` waiting for a permission or an answer, `✓`
  finished its turn. A project shows the most urgent status of its
  sessions, the status bar counts the sessions waiting for you, and the
  describe card has an `Activity` row.
- `claudio hooks install | uninstall | status` manage the Claude Code hooks
  that feed it. `claudio init` installs them. Only claudio's entries are
  touched; existing hooks are preserved.

- Desktop notifications, while claudio is open, when a session starts
  waiting for a permission or an answer and when it finishes its turn.
  They need the status hooks (`claudio hooks install`) and `notify-send`.
  `[notify] enabled = false` turns them off; `[notify] command = [...]`
  uses another notifier.

- Session titles of your own. A title set with `/rename` in Claude is now
  shown instead of the generated one, in the list, the starred panel and
  the describe card.
- Tickets. The leading issue keys of a title (`ACME-118 ACME-121 nightly
  ETL retries`) are the session's tickets, listed in the describe card.
- `:title <text>` sets the title of the session under the cursor and
  writes it to the transcript like `/rename`, so `claude --resume` shows
  it. On a running session the title shows in claudio at once and is
  written when the session ends.
- Titles in `~/.claude/tab-titles/<session id>`, the file kept by title
  hooks and other tools, are read and take precedence.

- `Today:` row in the banner: tokens of every assistant message written
  today, across all sessions and their subagents.

- `:artifacts` (key `a`): the files Claude created or edited in the
  session under the cursor, most recent first, with the tool used, how
  many times each was touched and a mark on the ones that no longer exist.
  Enter opens a file with the default application, `e` in `$EDITOR`, `f`
  switches between documents and every file.

- `:view` (key `v`): read a session's conversation inside claudio, without
  opening it. Shows prompts, replies and each tool call with the first
  lines of its result; text Claude Code generated on the user's behalf
  (command wrappers, caveats, reminders) is left out. `/` searches what was
  said, `n` / `N` move between matches, `t` expands the reasoning.

- Saved commands. `:cmd` lists the shell commands saved for the project
  under the cursor plus the global ones, and Enter runs one in a new
  terminal in that directory. `:cmd add [-g] <name> :: <command>` saves
  one; `e` opens `~/.config/claudio/commands.toml` in `$EDITOR`.

- `:handoff <focus>`: continue one part of a session's work in a new
  session. The session under the cursor is asked, headlessly and without
  modifying its transcript, for a note with only the context that part
  needs. The note is saved in `~/.claude/handoffs/<new session id>.md` and
  a new session opens in the same directory with it as first message,
  titled with the source session's tickets and a short summary.

- `[claude] remote_control = true` starts every session claudio opens with
  Remote Control enabled (`claude --remote-control`), named after the
  session title when it has one. Off by default.

- `.deb` and `.rpm` packages and static binaries for linux/amd64 and
  linux/arm64, published with each release together with `SHA256SUMS`.
- `make package` builds them locally; `scripts/package-test.sh` installs
  them in Debian and Fedora containers and checks the result.

- Window labels. The terminal window of every session opened from claudio
  is titled with the project, the session title and a short marker:
  `acme-api · ACME-118 nightly ETL retries [1a2b3c4d]`. Claude Code's own
  title is turned off for those sessions so the label stays.
  `[terminal] set_title = false` disables it.

### Changed

- `claudio version` reports the version injected at build time
  (`git describe`) instead of a hard-coded `0.1.0`.

- New sessions started from `:new` get their id up front
  (`claude --session-id <uuid>`).

- The three banner boxes share one height, so their bottom borders line up.

- Enter on a session that is already running focuses its window instead of
  refusing with a warning. Supported on i3 and sway (also switches
  workspace), Hyprland, and any X11 window manager with `xdotool`.

### Fixed

- Enter and `d` now work right after claudio starts. The table cursor was
  left unset until the first arrow / `j` / `k` press, so the first Enter on
  a fresh start was silently ignored.

- Sessions launched from a claudio that was itself started inside a Claude
  Code session (a shell opened from one, a hook, an agent) no longer inherit
  `CLAUDECODE`, `CLAUDE_CODE_CHILD_SESSION` and related variables. With
  them, the new session considered itself a child session and did not save
  its transcript.
- The launch script no longer breaks when the working directory contains a
  single quote or spaces.

- Token totals counted a message once per content block. Claude Code
  writes one transcript line per block and repeats the message's usage on
  each, so a reply with reasoning, text and two tool calls was counted
  four times. Totals are now taken once per message id.
- `TURNS` counted tool results and interruption markers as turns. It now
  counts what was typed.

- The AUR package now reports its version in `claudio version` instead of
  an unstamped build.

#### Earlier unreleased changes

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
