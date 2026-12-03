### Added

- `claudio wm`: shows the window manager claudio detected and what it can
  do. `claudio wm focus`, `snapshot` and `restore` focus a session window,
  print the layout of the workspaces holding some session windows, and
  prepare an empty workspace so those windows reopen in the same places
  and sizes (i3).
- Session windows opened in terminator carry a `WM_WINDOW_ROLE` of
  `claudio-<session id>`. A custom `[terminal] command` can use `{role}`.

### Changed

- Focusing a running session matches its window by role first, which does
  not depend on the window title, and by the title marker second.
