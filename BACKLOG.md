# Backlog

Identified-but-not-yet-implemented work for **claudio**. This file is the
canonical place to capture "for-the-future" items so they don't vanish
into chat scrollback. Add to it whenever a future task surfaces during
development; pick the section that fits, or open a new one.

When an item lands, move its line under the next release in `CHANGELOG.md`
and delete it from here.

## Status fields not yet surfaced

Fields Claude already emits in its status-line JSON that claudio caches but
doesn't display yet. All "free" to wire up — the data is already on disk.

- `cost.total_cost_usd` — dollars spent in this session. Highly visible
  metric; would fit in the detail row and describe card.
- `cost.total_lines_added` / `total_lines_removed` — code churn per
  session. Nice for the describe card or a separate `:cost` view.
- `cost.total_duration_ms` / `total_api_duration_ms` — wall-clock vs
  API time. Could surface as "session age" or "thinking time".
- `context_window.context_window_size` — model max (e.g. 1M for Opus 4.7,
  200K for Sonnet). Use to render CTX as `720k / 1M` instead of just `72%`.
- `context_window.total_input_tokens` / `total_output_tokens` /
  `current_usage.*` — more granular than the JSONL summary; could replace
  our aggregate parsing for live sessions when statusline cache is fresh.
- `effort.level` — `xhigh / high / medium / low / min`. Visible in detail
  row to remind the user what effort the session is running at.
- `exceeds_200k_tokens` — visual warning glyph in detail row when a
  session has grown past the typical compaction threshold.
- `model.display_name` — `Opus 4.7` instead of `claude-opus-4-7`.
  Cleaner column. We already shortMode the model string; this is even
  cleaner.
- `session_name` — Claude's calculated session title. Compare against the
  `aiTitle` we extract from JSONL; the statusline version may be newer
  on long-running sessions.

## Features

Larger work items, often touching multiple packages.

- **`claudio-lib` plugin / personal Claude resources library** — central
  store for the user's custom agents, skills, slash commands, hooks
  shared across all engagements. The user has explicit interest here;
  see project memory `project-claudio`.
- **`:check-redundant` command** — over a group of sessions (e.g. a
  parent project that has spawned many sub-sessions), use `claude -p`
  to ask Claude whether each candidate is subsumed by a designated
  "hub" session. Output: per-session SUBSUMED/INDEPENDENT verdict +
  one-line rationale, with multi-select to feed into `:delete`. Useful
  for cleaning up exploratory child sessions that have been folded
  into a parent context. See conversation 2026-05-19 for the manual
  jq + claude -p workflow this would automate.
- **Focus the existing terminal window when Enter is pressed on a live
  session** — instead of the current "refusing to resume" warning, find
  the window that owns the running claude process and bring it to the
  front. New package `internal/windowfocus` with a `Focuser` interface
  and detection that walks tools in order:
    1. `wmctrl` (X11 native + XWayland — covers ~85% of cases including
       most terminal emulators under Wayland that still use XWayland)
    2. `xdotool` (same coverage, alternative)
    3. `hyprctl dispatch focuswindow address:0x<id>` (Hyprland native)
    4. `swaymsg [con_id=<id>] focus` (sway native)
    5. `kdotool` / `qdbus` to KWin (KDE Wayland)
  PID-walk gotcha: `s.LivePID` is the claude (node) process, but the
  window belongs to the terminal emulator two or three levels up
  (claude → bash → terminator/alacritty/etc.). The implementation
  walks `/proc/<pid>/status` PPid until it finds a PID that owns a
  window. Fallback to today's refuse-warning if no focuser is
  available or the walk doesn't find a match (e.g. GNOME-Wayland
  pure with no extension installed). See conversation 2026-05-22 for
  the full feasibility analysis and tool matrix.
- **`:new` templates — behavior-oriented project bootstraps**
  Instead of always seeding a minimal CLAUDE.md, let the user pick a
  template at the name prompt (`Ctrl+T` opens a floating picker). Each
  template ships a directory whose contents are rendered (with minimal
  `{{.Name}}` / `{{.Date}}` / `{{.User}}` substitution) into the new
  project's root: CLAUDE.md, `.claude/agents/`, `.claude/skills/`,
  `.claude/commands/`, optional hooks in `.claude/settings.json`, and
  any other file the template wants to stage (e.g. `.gitignore`).

  Templates live under `~/.local/share/claudio/templates/` (shipped
  defaults installed by `claudio init`) with user overrides at
  `~/.config/claudio/templates/`. Each has a `manifest.toml` with name,
  description, tags, version, author.

  The framing is **collaboration policy**, not tech-stack scaffolding.
  Examples to ship as defaults:
    * **blank** — empty CLAUDE.md (today's behavior).
    * **4ds-fluency** — enforces the AI Fluency Framework's 4 Ds
      (Delegation, Description, Discernment, Diligence). CLAUDE.md
      sets the policy; skills `/delegate` `/discern` `/diligence`
      formalize the checkpoints; SessionStart hook surfaces a banner.
    * **tdd** — Claude refuses to write production code without an
      explicit test plan first.
    * **pair-programming** — Claude as junior dev: no 50+ line
      outputs without a review checkpoint.
    * **research** — long-context exploration with citation
      discipline.

  See conversation 2026-05-20 for the full 4ds-fluency template
  content (CLAUDE.md text, skills bodies, hook config) and the
  primitive-tradeoff table (CLAUDE.md vs skills vs agents vs hooks).

  Implementation phases:
    1. MVP — picker + copy engine + minimal templating + ship blank +
       4ds-fluency as defaults.
    2. CLI — `claudio template list / show / create <name>`.
    3. Sharing — `claudio template install <git-url>` to pull remote
       template repos; intersection with the `claudio-lib` plugin idea
       (personal-library of agents/skills/commands/templates).

  Honest caveats: templates are soft (Claude can be talked out of
  rules), skills require user opt-in, CLAUDE.md uses context budget,
  hard to A/B test discipline outcomes.
- **Subagent visualization in describe** — Task tool runs live as
  sub-JSONLs under `~/.claude/projects/<encoded>/<uuid>/subagents/`. The
  session describe card could nest them under their parent with `↪`.
- **`:usage` view** — dedicated screen for token / cost trends over
  hours / days / weeks. Could integrate with `ccusage` if installed.
- **Drill-down session detail** — turn-by-turn navigator within a
  session (model, tokens, tool calls, timestamps) instead of stopping at
  the describe card.
- **Watcher enchufado** — `internal/claudefs/watcher.go` exists but isn't
  wired in; replace the 5s polling tick with fsnotify so refreshes are
  immediate.
- **Persistent collapse state** — user-group `▼/▶` state is in-memory
  only and resets on claudio restart. Persist to a state file under
  `~/.cache/claudio/`.
- **Permanent delete from `:trash`** — currently you have to
  `rm -rf ~/.cache/claudio/trash/<uuid>/`. `:purge` or `:delete!` with
  confirm.
- **tmux backend** — original phase-3 idea: instead of always spawning a
  new terminal window, allow attaching to a persistent tmux session per
  Claude run so they survive claudio crashes.
- **`:help` slash command** — currently `?` opens the help card; the
  command-mode equivalent would be `:help` for discoverability.
- **Screenshot in README** — the mockup is OK but real screenshots /
  asciinema GIF would sell the project better on GitHub.
- **CI workflow** — `go test` + `go vet` + `go build` matrix on GitHub
  Actions. Cross-compile binaries for releases (linux/amd64, linux/arm64).

## Polish

Smaller UX/quality-of-life improvements.

- **Sticky toast severity** — errors that persist until the user
  dismisses them with `x` instead of auto-expiring at 7s.
- **1Hz clock in status bar** — the status bar lost its timestamp when
  the spinner was added. Add it back via a 1Hz tick if the user wants
  a permanent "last refreshed at".
- **Color in table cells** — the live `●` marker is plain because
  bubbles/table v1's `runewidth.Truncate` is not ANSI-aware. Either fork
  bubbles or write our own table renderer to restore the green dot
  inside cells.
- **Per-line virtual column expansion** — when the terminal is wider
  than necessary, instead of giving 100% of the slack to the few flex
  columns, distribute it across more columns to keep things balanced.

## Cross-platform

claudio is Linux-only today. To support more OSes:

- **macOS support** — live detection via `lsof` / `ps` instead of `/proc`;
  terminal launcher needs `osascript`/`open -a` paths for iTerm2 / Apple
  Terminal / Warp / etc.
- **Windows support** — entirely separate process discovery (`tasklist`)
  and terminal launching (Windows Terminal / wt.exe). Lower priority;
  most Claude Code users on Windows use WSL2 which inherits the Linux path.

## Performance & correctness

- **Per-turn timestamps in the JSONL parser** — currently we aggregate
  per-session and approximate windows from `LastActivity`. To do exact
  "tokens in last 5h" computations from JSONL (estimate-mode banner), the
  parser would need to track tokens per turn with each turn's timestamp.
- **`<synthetic>` is filtered as a model marker** but the related turns
  still count toward token totals. Verify whether that's correct or
  whether synthetic turns should be excluded from the totals.
- **Path encoding round-trip** — the lossy decoder (`-` ↔ `/`) is a
  fallback when the JSONL doesn't have a cwd field. For legacy sessions,
  consider attempting `os.Stat` on a few alternatives (split at each
  `-`) and picking the path that actually exists on disk.
- **Concurrent claudio processes** — two claudio instances racing on
  `projects.toml` could corrupt it. The atomic-temp-file write helps but
  isn't fully concurrent-safe. Acceptable for v1 (it's a per-user TUI),
  flag for the future.

## Honest unknowns

Things to verify before claiming they're done:

- **Rate-limit cap defaults** (`limit_5h = 220000000`, `limit_7d = 1B`)
  are guesses. Real values vary by Pro/Max tier and Anthropic doesn't
  publish them. The fallback estimate mode is only as good as these
  caps. Could expose calibration UI if a user wants to dial them in.
- **`session_id` field name in the statusline JSON** — confirmed today.
  If Anthropic ever changes the schema (e.g. renames to `id`), the
  per-session CTX column silently goes blank. Worth a smoke test.
- **Live process detection on minimal containers** — `/proc/<pid>/comm`
  works on stock Linux, but in some hardened containers `/proc` is
  restricted. Behavior in those is untested.
