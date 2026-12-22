### Changed

- claudio titles its own terminal window `claudio`, so a board can tell it
  from the other windows of a workspace.
- `boards.json` written by earlier builds of the development branch, one
  board per project, is split into one auto board per workspace the first
  time it is read; the old file is kept as `boards.json.v1.bak`.

### Fixed

- The activity panel stays on screen when it has nothing to list, with a
  line saying so, instead of disappearing.
