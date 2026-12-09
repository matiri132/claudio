### Added

- Titles that follow the ticket: when you type an issue key the session's
  title does not have, Claude asks whether to add it, with a proposal
  (`ACME-118` plus the current summary). On yes it runs
  `claudio title`. Each key is asked about once per session; lists of
  keys, standards (`UTF-8`), versions (`EKS-1.29`) and lower-case words
  are ignored. `[titles] ask_on_ticket = false` turns it off.
- `claudio title [--session <id>] <title>` sets a session's title from
  the command line (from inside a Claude session, that session's), and
  redraws its window header and status line badge.
