### Added

- `make try PR=<n> [LEVEL=1|2|3]` runs the binary of a pull request without
  replacing the installed one. Level 1 uses fictional fixtures, level 2 a
  copy of the real data, level 3 the real data with a backup and a diff on
  exit.
- `make smoke` runs binary-level checks in a throwaway `HOME`, including
  starting and quitting the TUI in a pseudo-terminal.
- CI on every pull request: build, vet, tests with the race detector, the
  smoke test and the binary uploaded as an artifact.

### Changed

- `claudio version` reports the version injected at build time
  (`git describe`) instead of a hard-coded `0.1.0`.
