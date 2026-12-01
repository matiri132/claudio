### Added

- Session titles of your own. A title set with `/rename` in Claude is now
  shown instead of the generated one, in the list, the starred panel and
  the describe card.
- Tickets. The leading issue keys of a title (`ACME-118 ACME-121 nightly
  ETL retries`) are the session's tickets, listed in the describe card.
- `:title <text>` sets the title of the session under the cursor and
  writes it to the transcript like `/rename`, so `claude --resume` shows
  it. On a running session the title shows in claudio at once and is
  written when the session ends.
- Titles in `~/.claude/tab-titles/<session id>`, the file kept by title
  hooks and other tools, are read and take precedence.
