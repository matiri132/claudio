### Added

- Session status. Each running session shows what it is doing in the first
  column: `◐` working, `!` waiting for a permission or an answer, `✓`
  finished its turn. A project shows the most urgent status of its
  sessions, the status bar counts the sessions waiting for you, and the
  describe card has an `Activity` row.
- `claudio hooks install | uninstall | status` manage the Claude Code hooks
  that feed it. `claudio init` installs them. Only claudio's entries are
  touched; existing hooks are preserved.
