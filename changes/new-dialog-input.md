### Fixed

- `:new` takes pasted text, accented letters and `ñ`, and a `:` no longer
  opens the command line while typing. The arrows, Home/End and word
  deletion work in every field.
- A long project name scrolls to keep the cursor on screen instead of
  running past the edge.

### Changed

- The task of a new session and the description of a new project are typed
  in a card that wraps the text, so all of it stays visible. Enter launches;
  Alt+Enter or Ctrl+J adds a line break. A task with line breaks, or longer
  than 1 KB, reaches Claude through a file instead of the terminal's command
  line.
