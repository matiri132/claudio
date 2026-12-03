### Fixed

- Sessions launched from a claudio that runs inside a Claude Code
  background session no longer register under that session's job and take
  its name. `claudio run` now also drops `CLAUDE_JOB_DIR`,
  `CLAUDE_CODE_HOST_SHORT_TEMP_DIRS` and every `CLAUDE_CODE_CHILD_*`
  variable.
