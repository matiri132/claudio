### Fixed

- Every text field takes pasted text, accented letters and `ñ`: the `:`
  command line, the `:new` prompts, the new-folder name in the `:move`
  browser and the `/` search of `:view`. The arrows, Home/End and word
  deletion work in all of them.
- A long line scrolls to keep the cursor on screen instead of running past
  the edge of the terminal.
- A `:` typed in a `:new` prompt or a folder name stays in the text instead
  of opening the command line.

### Changed

- The task of a new session and the description of a new project are typed
  in a card that wraps the text, so all of it stays visible. Enter launches;
  Alt+Enter or Ctrl+J adds a line break. A task with line breaks, or longer
  than 1 KB, reaches Claude through a file instead of the terminal's command
  line.
