### Fixed

- A closed session no longer shows as open because a `claude` helper
  process runs in its folder: the background-session supervisor
  (`claude daemon run`, which runs in the home directory), `claude mcp
  serve`, `claude update` and the other subcommands that run no session
  are not taken for sessions.
