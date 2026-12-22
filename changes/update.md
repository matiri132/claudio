### Added

- `claudio update` installs the latest version from the channel the
  running binary comes from: a release binary takes the latest GitHub
  release, checked against its `SHA256SUMS`; a build from source rebuilds
  the latest `main` (needs `git` and `go`). `--release` and `--main` switch
  channel, `--check` only reports, `--force` reinstalls or goes back. The
  new binary is run before it replaces the current one, which is kept as
  `~/.cache/claudio/claudio.prev`, and its `claudio init` refreshes the
  installed scripts. A binary installed by a package manager is left to it.
