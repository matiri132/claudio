### Changed

- claudio titles its own terminal window `claudio`, so a board can tell it
  from the other windows of a workspace.
- `boards.json` of 2.1.0, one board per project, is split into one saved
  board per workspace the first time it is read, so no board of 2.1.0 is
  dropped by `[boards] auto_expire`; the old file is kept as
  `boards.json.v1.bak`.

### Fixed

- The activity panel stays on screen when it has nothing to list, with a
  line saying so, instead of disappearing.
