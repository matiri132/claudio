### Added

- `:handoff <focus>`: continue one part of a session's work in a new
  session. The session under the cursor is asked, headlessly and without
  modifying its transcript, for a note with only the context that part
  needs. The note is saved in `~/.claude/handoffs/<new session id>.md` and
  a new session opens in the same directory with it as first message,
  titled with the source session's tickets and a short summary.
