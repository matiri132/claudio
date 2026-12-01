### Added

- `TICKET` column in the session list: the main ticket and `+N` when the
  session has more. The `TITLE` column shows the summary alone, so it no
  longer loses its width to issue keys.
- `:ticket add KEY..`, `:ticket rm KEY..` and `:ticket main KEY` add or
  remove tickets of the session under the cursor, or make one the main
  ticket, without retyping the title. `:ticket` alone lists them. Keys can
  be typed in lower case.
- `:handoff KEY.. :: <focus>` gives the new session only those tickets;
  `:handoff :: <focus>` gives it none. Without the prefix it still inherits
  every ticket of the source session.
