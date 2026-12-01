# Change fragments

One file per pull request, named after the branch (`changes/<slug>.md`),
with the user-facing lines that belong in `CHANGELOG.md`. Fragments are
folded into the changelog when a version is tagged, so parallel pull
requests never conflict on the changelog itself.

Format: a `### Added`, `### Changed` or `### Fixed` heading followed by
bullets, exactly as they should read in the changelog.
