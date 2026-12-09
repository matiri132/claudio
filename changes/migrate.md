### Added

- `claudio migrate`: estimates a title with tickets for the sessions active
  in the last 14 days (`--days N`) from what they contain, and writes an
  editable plan without changing anything. `claudio migrate --apply`
  writes the titles (a running session's when it stops), updates the
  installed status line and hook scripts, and logs the previous titles.

### Fixed

- claudio recognised its own status line and status hooks only when
  `XDG_DATA_HOME` had the same value as when they were installed. From a
  shell without that variable, `claudio init` installed a second copy and
  pointed Claude at it. They are now recognised by name in any folder,
  and refreshed where they are.
