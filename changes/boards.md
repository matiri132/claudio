### Added

- Boards: two or more claudio sessions on an i3 workspace of their own
  (no other window but claudio's; `[boards] min_sessions`, which can be 1)
  make a board, named after their main
  project and the workspace (`acme-api · ws 3`), with the layout of the
  workspace. claudio looks every two minutes and the board follows its
  sessions: one moved onto the workspace joins, one moved away leaves.
  The activity panel shows each board beside every project it touches,
  with its state, workspaces and number of sessions; `b` (or `:board`)
  opens the full list.
- Saved boards: `w` on a board card (or `:board save`) keeps it listed
  whatever its age; `w` again, or `:board unsave`, makes it auto again.
  `:board rename <name>` names a board and saves it. An auto board closed
  for longer than `[boards] auto_expire` (`"3d"` by default; `"0"`: never)
  is forgotten. Suspending an auto board saves it.
- `:board suspend` closes the windows of a board and ends its sessions; the
  conversations are kept. `:board resume` reopens them on a new, empty
  workspace with the same layout and window sizes. A board whose windows
  went away without a suspend, as after a reboot, resumes the same way.
  `:board forget` (`x` in the list) drops a board from the list and leaves
  its windows open; `D` on a board card in the activity panel (or in the
  list, or `:board delete`) closes the windows of its open sessions, ends
  them and drops the board, after asking. The conversations are kept.
- `[boards] autosave` in `config.toml` sets the interval (`"2m"` by default)
  or turns the automatic save off.

### Changed

- `claudio wm restore` prepares a new workspace named `N: <name>` with the
  lowest free number, so it can be reached with the usual `$mod+N` binding.
