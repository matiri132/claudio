### Added

- Window labels. The terminal window of every session opened from claudio
  is titled with the project, the session title and a short marker:
  `acme-api · ACME-118 nightly ETL retries [1a2b3c4d]`. Claude Code's own
  title is turned off for those sessions so the label stays.
  `[terminal] set_title = false` disables it.

### Changed

- Enter on a session that is already running focuses its window instead of
  refusing with a warning. Supported on i3 and sway (also switches
  workspace), Hyprland, and any X11 window manager with `xdotool`.
