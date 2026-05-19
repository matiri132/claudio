# Backlog

Identified-but-not-yet-implemented work for **ctui**. This file is the
canonical place to capture "for-the-future" items so they don't vanish
into chat scrollback. Add to it whenever a future task surfaces during
development; pick the section that fits, or open a new one.

When an item lands, move its line under the next release in `CHANGELOG.md`
and delete it from here.

## Status fields not yet surfaced

Fields Claude already emits in its status-line JSON that ctui caches but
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

- **`ctui-lib` plugin / personal Claude resources library** — central
  store for the user's custom agents, skills, slash commands, hooks
  shared across all engagements. The user has explicit interest here;
  see project memory `project-ctui`.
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
  only and resets on ctui restart. Persist to a state file under
  `~/.cache/ctui/`.
- **Permanent delete from `:trash`** — currently you have to
  `rm -rf ~/.cache/ctui/trash/<uuid>/`. `:purge` or `:delete!` with
  confirm.
- **tmux backend** — original phase-3 idea: instead of always spawning a
  new terminal window, allow attaching to a persistent tmux session per
  Claude run so they survive ctui crashes.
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

ctui is Linux-only today. To support more OSes:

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
- **Concurrent ctui processes** — two ctui instances racing on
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
