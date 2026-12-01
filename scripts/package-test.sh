#!/usr/bin/env bash
# Installs the packages built by `make package` in clean containers and
# checks the installed binary. Needs docker (or podman via DOCKER=podman).
#
#   scripts/package-test.sh            # amd64 .deb on Debian and .rpm on Fedora
#
# Exit code 0 means both packages install with their package manager,
# pull their dependency (jq) and the binary reports the packaged version.

set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
DOCKER="${DOCKER:-docker}"

deb="$(ls dist/claudio_*_amd64.deb 2>/dev/null | head -1)"
rpm="$(ls dist/claudio-*.x86_64.rpm 2>/dev/null | head -1)"
[ -n "$deb" ] && [ -n "$rpm" ] || { echo "package-test: run 'make package' first" >&2; exit 2; }

# What must hold inside the container once the package is installed.
# LIST prints the files of the installed package (set per distribution).
# File presence under /usr/share/doc is checked through the package
# manifest: slim images are configured to skip doc files at install time.
# The binary is looked up through PATH: Fedora resolves /usr/bin through
# /usr/sbin.
check='
set -e
command -v claudio >/dev/null || { echo "  claudio not in PATH"; exit 1; }
v="$(claudio version)"; echo "  version: $v"
case "$v" in "claudio dev"*|"") echo "  unstamped binary"; exit 1 ;; esac
command -v jq >/dev/null || { echo "  dependency jq not installed"; exit 1; }
files="$($LIST)"
for f in /usr/bin/claudio /usr/share/claudio/BACKLOG.md /usr/share/doc/claudio/LICENSE /usr/share/doc/claudio/README.md; do
  echo "$files" | grep -qx "$f" || { echo "  package does not ship $f"; exit 1; }
done
test -f /usr/share/claudio/BACKLOG.md
export HOME=/tmp/h; mkdir -p "$HOME"
claudio init >/dev/null
grep -q statusline.sh "$HOME/.claude/settings.json" || { echo "  init did not wire the statusline"; exit 1; }
grep -q status-hook.sh "$HOME/.claude/settings.json" || { echo "  init did not wire the status hooks"; exit 1; }
echo "  ok"
'

fail=0
echo "== $deb on debian:stable-slim"
"$DOCKER" run --rm -v "$PWD/dist:/pkg:ro" debian:stable-slim bash -c "
  apt-get update -qq >/dev/null && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq /pkg/$(basename "$deb") >/dev/null && LIST='dpkg -L claudio' && $check" || fail=1

echo "== $rpm on fedora:latest"
"$DOCKER" run --rm -v "$PWD/dist:/pkg:ro" fedora:latest bash -c "
  dnf install -y -q /pkg/$(basename "$rpm") >/dev/null 2>&1 && LIST='rpm -ql claudio' && $check" || fail=1

[ "$fail" -eq 0 ] && echo "package-test: PASS" || echo "package-test: FAIL"
exit "$fail"
