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
- **Focus the window of a session that was not opened from claudio** —
  Enter on a running session focuses its window by the marker claudio puts
  in the window title, so a session started by hand with `claude` cannot
  be found. Ideas: walk `/proc/<pid>/status` PPid up to the terminal
  emulator and match its windows (ambiguous for single-process emulators
  such as terminator), or a SessionStart hook that sets the title.
- **Follow title changes in the window label** — the label is written when
  the window opens; a later `:title` or `/rename` does not update it.
- **Select the right tab** — when a session lives in a tab that is not the
  active one, focusing raises the window but does not switch tabs.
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
- **Board view with session cards** — inside a board, one card per session
  with its ticket, state and time in it (`working 3m`, `needs you 40s`),
  context and cost; counters of working / waiting sessions in the panel.
- **Attention queue** — the sessions that wait for the user first, then
  the finished ones, oldest first; one key jumps to the next and focuses
  its window. A session stays marked until it is looked at.
- **Boards on sway and Hyprland** — they can focus and list windows, but
  have no equivalent of i3's `append_layout`; restoring would mean moving
  and resizing each window after it opens.
- **Boards across a `/clear` or `/resume` inside a window** — the window's
  role names the session it was opened for; follow the session the process
  reports (`~/.claude/sessions/<pid>.json`) instead.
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
- **Green live dot** — the live `●` marker is still plain. Cells can carry
  colour now (`internal/tui/table`, the project names use it), so this is
  only a matter of styling the marker.
- **Per-line virtual column expansion** — when the terminal is wider
  than necessary, instead of giving 100% of the slack to the few flex
  columns, distribute it across more columns to keep things balanced.
- **★ glyph in detail rows for starred sessions** — currently the star
  status is only visible via the top "Starred" panel and by toggling
  with `s`. Adding a leading ★ in the session detail rows would make
  starred sessions identifiable while browsing inside a project group
  (today, you have to drill back out to see the panel). No longer
  blocked: `internal/tui/table` truncates styled cells correctly.
- **Starred panel: more than 9 with paging** — `1`-`9` covers the
  common case but power users may pin >9. Could add `0` to scroll the
  panel one page, or surface paging arrows in the panel header.
- **Starred sort modes** — today the panel sorts by `LastActivity`
  desc. Could add a `:starred sort` verb to switch between recency /
  alphabetical / pinned-order (manual reorder via `J`/`K` in detail
  view).
- **Layout-agnostic ⇧1-9 (unstar)** — current mapping reads the literal
  shifted-digit symbols `!@#$%^&*(` (US layout). On Spanish/Latin
  layouts Shift+digit produces different symbols (`"·/()` for some
  positions), so the hotkey misfires for those users. Fix: detect
  modifiers via `tea.KeyMsg.Mod` (bubbletea v2 feature) or move to
  layout-independent `Alt+1-9` aliases.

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

## Multi-backend refactor — remaining phases

R1 + R2 landed (interface + Claude wrapper, non-invasive). Pending,
in recommended execution order:

- **Prerequisite — Golden tests for `ListSessions()` and
  `ParseSummary()`.** Snapshot the current output against anonymized
  JSONL fixtures under `testdata/claude/`. Without this, R3 lands
  blind on a 3,087-LOC file with no regression net. Estimated 1 day.
  Blocks R3.
- **R3 — TUI consumes Registry.** Replace direct `claudefs.*` /
  `statusline.*` / `mover.*` calls in `internal/tui/sessions.go` with
  `*backend.Registry` lookups. Banner still says "Claude" literally
  (cleaned up in R8). Highest-risk phase because sessions.go is
  3,087 LOC. Gated on the golden tests above.
- **R4 — Move `internal/claudefs/` under `internal/backend/claude/transcript/`.**
  Mechanical move + import rewrite. No behavior change.
- **R5 — Move `internal/statusline/` under `internal/backend/claude/statusline/`.**
  Convert package-level functions to methods on the Claude backend's
  Telemetry. Keep `claudio statusline ...` subcommand as alias.
- **R6 — Move `procs.FindLiveProcesses` and Claude-specific bash-script
  generation in `terminal/spawn.go` under `backend/claude/`.** The
  generic `terminal.Launch(argv, cwd)` primitive stays.
- **R7 — Move `mover.EncodeCwd` + `mover.Move` + `mover.ConsolidateGroup` under `backend/claude/`;
  extract the generic JSONL-line-rewrite helper into
  `internal/jsonlrewrite/`. Migrate `projects.toml` schema to v2 with
  backend-prefixed session keys (`claude:<uuid>`).**
- **R8 — Capability-aware UI.** Banner becomes one section per backend.
  Hardcoded "Claude" strings in TUI replaced by `backend.DisplayName()`
  (audit: ~30 literal "Claude" occurrences in `internal/tui/sessions.go`
  alone, mostly in help cards, banner labels, and toast/warn messages).
  TUI hides features whose backend doesn't implement the optional
  capability (Mover / TelemetryProvider).
- **R9 — `docs/BACKENDS.md`** with the interface contract, a skeleton
  backend, and the capability matrix for known backends.

## `:new` wizard — future steps

The 3-step wizard ships today (name → location → description). The
user flagged future enhancements:

- **Project templates.** After step 1 (name), insert an optional step
  to pick a template (e.g. `go-cli`, `node-api`, `python-script`).
  Selecting a template would seed initial files (Dockerfile, CI,
  README skeleton, .gitignore) on top of the CLAUDE.md seed and
  potentially pre-fill the description with template-specific
  guidance for `/init`. New `[new] default_template = "..."` setting.
  Plug-in point: `internal/templates/` package with one file per
  template + a registry. The `[new]` config section is already
  reserved for this.
- **Quick-pick location.** Step 2 currently shows a single suggested
  base + a y/n + a browser fallback. A k9s-style picker of "common
  parents" (unique `filepath.Dir` of all existing projects, sorted by
  use frequency) would let users hop to their favorite parent dirs
  in one keystroke instead of typing or browsing. Backed by
  metadata-tracked usage counts so it learns over time.

## Cleanup candidates

Small follow-ups left intentionally for later so the current task
stayed scoped.

- **Drop `Claude.Limit5h` / `Claude.Limit7d` from `internal/config`**.
  These configured the per-window caps for the JSONL-aggregate
  fallback that produced the bogus 1329% values. Now that the
  fallback is gone (banner reads exclusively from the statusline
  cache), the fields and their `defaultLimit5h` / `defaultLimit7d`
  defaults are dead code. BurntSushi/toml tolerates extra keys so
  removing won't break existing `~/.config/claudio/config.toml`
  files, but waited a release so users have time to clean them up.

## Evaluated and not pursued

Ideas that surfaced, were analyzed, and rejected (or paused) on
purpose. Kept here so we don't re-investigate them from scratch.

- **`POST /v1/messages` ratelimit headers as a banner metric**
  (proposed 2026-05-29). The Anthropic API returns
  `anthropic-ratelimit-{requests,tokens,input-tokens,output-tokens}-*`
  headers on every response — could be pinged at startup with a
  1-token call to surface remaining capacity. Rejected because:
  (a) those are per-API-key 1-minute window limits, NOT the 5h/7d
  plan quotas claudio already shows from the statusline JSON; (b) it
  requires an `ANTHROPIC_API_KEY` which most claudio users (Pro/Max
  subscribers) don't have separate from their OAuth; (c) adds a
  network dependency at startup. If we ever want API-direct visibility
  for power users on metered billing, the implementation sketch is in
  the chat log of this date.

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
