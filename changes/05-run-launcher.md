### Added

- `claudio run`: the command the terminal emulator executes for every
  session claudio opens. It builds the `claude` invocation inside the
  terminal and replaces itself with it. `--dry-run` prints the binary,
  directory, arguments and the names of the environment variables it would
  drop, without starting anything.

### Changed

- New sessions started from `:new` get their id up front
  (`claude --session-id <uuid>`).

### Fixed

- Sessions launched from a claudio that was itself started inside a Claude
  Code session (a shell opened from one, a hook, an agent) no longer inherit
  `CLAUDECODE`, `CLAUDE_CODE_CHILD_SESSION` and related variables. With
  them, the new session considered itself a child session and did not save
  its transcript.
- The launch script no longer breaks when the working directory contains a
  single quote or spaces.
