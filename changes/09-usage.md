### Added

- `Today:` row in the banner: tokens of every assistant message written
  today, across all sessions and their subagents.

### Fixed

- Token totals counted a message once per content block. Claude Code
  writes one transcript line per block and repeats the message's usage on
  each, so a reply with reasoning, text and two tool calls was counted
  four times. Totals are now taken once per message id.
- `TURNS` counted tool results and interruption markers as turns. It now
  counts what was typed.

### Changed

- The three banner boxes share one height, so their bottom borders line up.
