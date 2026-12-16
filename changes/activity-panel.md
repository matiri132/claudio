### Added

- The home screen is split in two: the project list on top and, below it,
  an activity panel with the sessions that are open, starred or used in the
  last three days, as cards grouped by project. Each card shows the main
  ticket, the status and for how long, the title, the context use and the
  last activity. Tab moves the focus between the list and the panel; Enter
  on a card focuses the window of an open session or resumes a closed one,
  and `d`, `s`, `:ticket`, `:title`, `:view` and the other session commands
  act on it.
- Boards appear in the activity panel, framed in their project's colour on
  the right of the project's cards, with their state, workspaces and
  sessions, instead of a box of their own above the project list. Enter on
  a board opens the board list on it. `B` minimizes every board to a square
  in its project's colour (`▦` and its workspaces) or expands them back;
  the choice is kept across restarts.
- In the panel, the arrows and `hjkl` move to the nearest card in that
  direction, as the cards sit on screen.
- `M` in the panel writes one message to every open session of a board,
  or of the board of the session's project, or to the session alone when
  its project has none. The box takes several lines (Enter breaks the
  line, `Ctrl+S` sends). The message goes through each session's
  cross-session inbox socket, so no window takes the focus; claude 2.1.224
  or later opens one. Each Claude reads it as a message from another
  session: it cannot approve a permission prompt, a `/command` in it is
  plain text, and a session that skips permission prompts holds it for
  its user.
- `[activity]` in `config.toml` sets what the panel lists, with times like
  `12h`, `3d` or `1w` counted from a session's last message:
  `closed_idle` (closed sessions, `"3d"` by default; `"0"`: none),
  `open_idle` (open sessions with no message for that long leave; `"0"`,
  the default, keeps them all), `show_closed` and `show_starred` (`false`
  hides the closed sessions, or the starred ones that are neither open nor
  recent). `:activity <time>` changes `closed_idle` until claudio exits,
  and `:activity` hides or shows the panel.

### Changed

- The ★ Starred panel above the project list is gone: starred sessions
  appear in the activity panel, whatever their age, and the first nine
  carry their number key there. `1`…`9` and `Shift+1`…`9` work on the home
  screen only, and `:starred` is replaced by `:activity`. A hidden starred
  panel does not carry over: the activity panel starts visible.
