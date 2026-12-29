# Extending the TUI

Features plug into `internal/tui` through the extension points below. Each one is
used from an `init()` in the feature's own file, so two features never edit
the same lines. Logic lives in its own package under `internal/` and does
not import `internal/tui`; only a thin `internal/tui/feat_<name>.go` does
the wiring.

## Commands — `RegisterCommand`

```go
func init() {
    RegisterCommand(Command{
        Names:   []string{"artifacts", "art"},
        Usage:   ":artifacts",
        Help:    "files Claude wrote in the session under the cursor",
        Key:     "a",                       // optional single-key shortcut
        KeyHelp: "artifacts of the session",
        Run: func(a *App, rest string) tea.Cmd {
            s := a.Sessions().CursorSession()
            if s == nil {
                a.Sessions().Warn("no session under the cursor")
                return nil
            }
            return a.OpenOverlay(newArtifactsOverlay(*s))
        },
    })
}
```

The command appears in the help card by itself. Registering a verb or a key
that already exists panics at start-up, so a clash fails the first test run.
`Key` only fires in the project list and the session list; `KeyHint`, when
set, is its short label in the footer of both lists.

## Keys — `RegisterKeys`

```go
RegisterKeys(ScopeArtifacts,
    Binding{Keys: "↵", Hint: "open", Help: "open with the desktop's default application"},
    Binding{Keys: "D", Hint: "delete", Help: "delete the file, after asking", Danger: true},
)
```

The key registry describes every key, per `Scope`; handling a key stays in
the view's `Update`. Footers are drawn from it with `hintLine(scope)` or
`hints(scopes, skip...)`, and the help card lists every scope as a section.
`Hint` is the footer text (empty keeps the key out of the footer), `Help`
the help card text, `Danger` draws the key in red, and `Tag` lets a footer
leave the key out while it does not apply. A scope that is not one of the
built-in ones becomes a section of its own, titled with its value.
Describing the same keys twice in a scope panics.

## Header — `RegisterHeaderPart`, `RegisterHeaderMetric`

The first line of every screen holds the breadcrumb, the session counts and
the rate limits. `RegisterHeaderPart` adds a segment after the counts (`""`
hides it); `RegisterHeaderMetric` adds a `label value` pair on the right,
before the rate limits, which the header drops first when the window is
narrow. Both run on every render and must only read values computed
elsewhere.

## Views — `Overlay`

An `Overlay` replaces the body and the footer and keeps the header, with
its `Title()` as breadcrumb, and the toast. `HelpLine()` is the footer:
draw it from the key registry, or return plain `[k] text • [k] text`. Return `nil` from `Update` to close it.
Non-key messages (the result of the overlay's own commands, ticks) reach
both the overlay and the list underneath. Implement `TextCapturer` when the
overlay has a text input, so `:` is typed into it instead of opening
command mode.

## Panels above the project list — `RegisterMainPanel`

A `MainPanel` returns the lines of a framed box for a width, or nil. The
project list draws the panels between the header and the table and gives
the table the rows left; return `PanelsChangedMsg{}` from a command when a
panel may have changed height. Panels are hidden below 30 rows.

## Session data — `RegisterSessionEnricher`

Runs after transcripts are parsed, off the UI goroutine, and fills fields of
`domain.SessionSummary` in place (`Status`, `CustomTitle`, `Tickets`). It
must leave a session untouched when it has nothing to add.

## Describe card and list glyph

- `RegisterSessionCardLines` appends `Label: value` rows to the session card.
- `sessionMarker` is the one-cell glyph of the first column; it must return
  plain text because the table measures cells without understanding ANSI.
- `displayTitle` is the title used everywhere: `CustomTitle`, else `Title`.

## Boards in the activity panel — `RegisterBoards`

```go
func init() {
    RegisterBoards(BoardHooks{
        List:        func() ([]activity.Board, error) { /* every board */ },
        Open:        func(a *App, b activity.Board) tea.Cmd { /* Enter on a card */ },
        ToggleSaved: func(a *App, b activity.Board) tea.Cmd { /* w on a card */ },
        Delete:      func(a *App, b activity.Board) tea.Cmd { /* D on a card */ },
    })
}
```

The activity panel of the home screen lists every board it gets, as a card
beside each project in `Board.Projects`, with `State`, `Saved` and `Note` on it; the
title counts each `ID` once. `List` runs on every refresh, whenever a
feature returns `PanelsChangedMsg{}` and after every `ResultMsg`, so it
reads state kept in memory. The feature forgets old boards itself.
`Board.SessionIDs` are the sessions `M` writes to. The boards feature
(`feat_boards.go`) is the one registration today.

## Reading transcripts — `internal/transcript`

`transcript.Scan(path, fn)` is the tolerant JSONL reader for everything
beyond the per-session summary. Do not parse the JSONL by hand elsewhere:
the format is internal to Claude Code and this package is the one place
that absorbs its changes. Token usage is repeated on every line of a
message, so totals are deduplicated by `Message.ID`.

## Editing Claude's settings — `internal/claudesettings`

`Load` / `Save` are the only way to edit `~/.claude/settings.json`: unknown
keys are preserved and writes are atomic.

## Tests

- `testkit.Home(t)` isolates `HOME` and the XDG dirs; `testkit.FixturesRoot()`
  points at the fictional transcripts in `testdata/claude/`.
- `newTestApp(t)`, `press`, `typeCommand` and `snapshot` in
  `internal/tui/snapshot_test.go` render a screen and compare it with a
  golden file. Regenerate with `go test ./... -update` and read the diff.
- Fixtures and examples use fictional names only.

## Window managers — `internal/wm`

Nothing outside `internal/wm` talks to a window manager. `wm.Detect` returns
a `Manager` (focus); optional capabilities are separate interfaces
(`LayoutManager` for saving and restoring a workspace layout,
`WindowLister` for listing claudio's windows with their workspace, `Closer`
for closing one, `Decorator`, `Locator`) that callers type-assert. To support another window manager, add a type that implements
`Manager`, and the capabilities it can provide, and a case in `Detect`.
Windows are identified by `wm.WindowID` (role and title marker); layouts are
`wm.Layout`, claudio's own tree, translated by each implementation.
