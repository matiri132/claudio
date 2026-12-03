### Added

- Client headers. Every session window claudio opens gets a title bar in
  its client's colour, with the client in bold, the tickets and the summary
  (i3 and sway). It updates when the title, the tickets or the colour
  change, and it also appears on windows opened by claudio 2.0.
- The same client badge, in the same colour, at the start of Claude Code's
  status line, for every session claudio knows about.
- Clients come from the folder: `[clients] roots` (default
  `~/clientes/*`). Colours come from a fixed palette by name, from
  `[clients.colors]`, or from `:color #rrggbb` in claudio.
- `Client` row in the session describe card.
- `[terminal] set_header = false` turns the window headers off.

### Changed

- `claudio init` updates the installed status line and status hook scripts
  to the current version instead of leaving the old ones.
