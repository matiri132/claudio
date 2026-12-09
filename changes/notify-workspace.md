### Added

- Notifications say where the session is: on i3 and sway the title starts
  with the workspace of the session's window, `(2) acme-api: finished`.
- Clicking a notification takes you to the session's window, switching to
  its workspace. Needs `notify-send` with `--action` and a notification
  daemon that runs the default action on click (dunst:
  `mouse_left_click = do_action, close_current`).
- `claudio wm where <id|role>` prints the workspace that holds a session
  window; `claudio wm` lists the new `workspaces` capability.
