### Changed

- The home screen is one tree: client, project, session. It replaces the
  activity panel, and the project and session lists move behind `Tab`. Projects below a
  client root hang from their client; the others are rows of their own.
  Each session takes two lines: its main ticket, its status and for how
  long, then its title, its context use, its cost and its last activity.
  The projects with someone waiting come first, and a client or project
  row carries the most urgent status of its sessions, so a folded row
  still says someone waits.
- By default the tree lists the open sessions and the ones used within
  `[activity] closed_idle`; the rest waits in a folded History at the
  bottom. `:activity` now switches between that and every session, and the
  choice is kept across restarts. `:activity <time>` still changes
  `closed_idle` until claudio exits.
- Starred sessions are pinned on top, in the order they were starred; the
  number keys follow that order.
- Boards are rows under each project they touch, before its sessions,
  with a blank line above and below so they stand apart.
  Enter resumes a board on a new workspace, or takes you to it while it is
  open; `S` suspends it, `w` saves it, `D` closes and deletes it.
- `D` on a session sends it to the trash, after asking.
- The header counts the sessions that finished a turn you have not looked
  at (`✓ 2 unseen`) instead of every finished one.

### Added

- `Tab` switches between the tree and the project table, the list of
  every project with its sessions, turns, tokens and last activity; Enter
  on a project lists all its sessions, old ones included. claudio opens on
  the view used last (`[ui] view` in `projects.toml`). `:projects` and
  `:sessions` do the same from any screen. User groups (`:group`) stay in
  the project table, drawn like the tree: each group in capitals and in a
  colour of its own, with a bar of that colour on its projects; the tree
  groups by client instead.
- `/` filters the tree by client, project, ticket or title as you type,
  over every session, History included. Enter keeps the filter, Esc drops
  it.
- A session that needs you or finished its turn stays tinted until you
  look at it: Enter on it in claudio, or focus its window (i3, sway).
- The estimated cost of each session, as Claude Code's status line
  reports it (`$3.10`).
- `l`/`→` unfolds a row and `h`/`←` folds it or goes up to its parent;
  `g`/`G` and `Ctrl+D`/`Ctrl+U` move to the ends or by a quarter screen.

### Removed

- `B`, which minimized the boards.
- `RegisterMainPanel`, for extensions: nothing draws panels above the
  tree.
