### Added

- Boards: every two minutes claudio saves, per project, the sessions open in
  claudio windows and the layout of their workspaces. The activity panel of
  the home screen shows each board as a card under its project, with its
  state, workspaces and number of sessions; `b` (or `:board`) opens the
  full list.
- `:board suspend` closes the windows of a board and ends its sessions; the
  conversations are kept. `:board resume` reopens them on new, empty
  workspaces with the same layout and window sizes. A board whose windows
  went away without a suspend, as after a reboot, resumes the same way.
- `:board save` makes what is open now the project's board; `:board forget`
  drops a board from the list.
- `[boards] autosave` in `config.toml` sets the interval (`"2m"` by default)
  or turns the automatic save off.

### Changed

- `claudio wm restore` prepares a new workspace named `N: <name>` with the
  lowest free number, so it can be reached with the usual `$mod+N` binding.
