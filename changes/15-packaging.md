### Added

- `.deb` and `.rpm` packages and static binaries for linux/amd64 and
  linux/arm64, published with each release together with `SHA256SUMS`.
- `make package` builds them locally; `scripts/package-test.sh` installs
  them in Debian and Fedora containers and checks the result.

### Fixed

- The AUR package now reports its version in `claudio version` instead of
  an unstamped build.
