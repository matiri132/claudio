### Added

- Client headers. Every session window claudio opens gets a title bar in
  its client's colour, with the client in bold, the tickets and the summary
  (i3 and sway). It updates when the title, the tickets or the colour
  change, and it also appears on windows opened by claudio 2.0.
- The same client badge, in the same colour, at the start of Claude Code's
  status line, for every session claudio knows about.
- Clients come from the folder: `[clients] roots` (default
  `~/clientes/*`). Colours come from a fixed palette by name, from
  `[clients.colors]`, or from claudio.
- Project names in the project and session lists are drawn in their
  colour. Every project uses its client's colour until it is given its own.
- `:color` opens a palette picker for the project under the cursor: Enter
  for that project, `c` for its whole client, `r` back to the client's
  colour. `:color #rrggbb`, `:color client #rrggbb` and `reset` do the same
  without the picker.
- `Client` and `Colour` rows in the session describe card; the colour
  row says where it comes from.
- `[terminal] set_header = false` turns the window headers off.

### Changed

- `claudio init` updates the installed status line and status hook scripts
  to the current version instead of leaving the old ones.

### Fixed

- Coloured text in a table cell no longer shifts the columns after it or
  cuts the selection highlight short. claudio now carries its own copy of
  the table component (`internal/tui/table`, MIT, from Bubbles v1.0.0)
  with ANSI-aware truncation.
