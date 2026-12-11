### Added

- The home screen is split in two: the project list on top and, below it,
  an activity panel with the sessions that are open, starred or used in the
  last three days, as cards grouped by project. Each card shows the main
  ticket, the status and for how long, the title, the context use and the
  last activity. Tab moves the focus between the list and the panel; Enter
  on a card focuses the window of an open session or resumes a closed one,
  and `d`, `s`, `:ticket`, `:title`, `:view` and the other session commands
  act on it.
- Boards appear in the activity panel as a card under their project, with
  their state, workspaces and sessions, instead of a box of their own above
  the project list. Enter on a board card opens the board list on it.
- `[activity] days` in `config.toml` sets how many days back the panel
  looks (`0`: open and starred sessions only). `:activity <days>` changes
  it until claudio exits, and `:activity` hides or shows the panel.

### Changed

- The ★ Starred panel above the project list is gone: starred sessions
  appear in the activity panel, whatever their age, and the first nine
  carry their number key there. `1`…`9` and `Shift+1`…`9` work on the home
  screen only, and `:starred` is replaced by `:activity`. A hidden starred
  panel does not carry over: the activity panel starts visible.
