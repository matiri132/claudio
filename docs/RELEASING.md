# Releasing claudio

A version is cut from `main` in two steps: a release candidate that is
used for a few days, then the final tag on the same commit.

## Before tagging

```bash
git switch main && git pull
go vet ./... && go test -race ./...
make smoke
make package VERSION=v2.0.0-rc.1
scripts/package-test.sh        # installs the .deb and .rpm in containers
```

All four must pass. `package-test.sh` needs docker.

Fold the change fragments into the changelog: move the content of every
`changes/*.md` (except `changes/README.md`) under a new
`## [2.0.0] - <date>` heading of `CHANGELOG.md`, grouped by `Added`,
`Changed` and `Fixed`, then delete the fragments and commit.

## Release candidate

```bash
git fetch origin && git tag v2.0.0-rc.1 origin/main && git push origin v2.0.0-rc.1
```

Always tag `origin/main` explicitly (`git tag v2.0.0-rc.1 origin/main`):
a bare `git tag` uses whatever branch is checked out. Creating the release
from the GitHub UI also works; the workflow attaches the files to it.

The `release` workflow tests, builds binaries for linux/amd64 and
linux/arm64, the `.deb` and `.rpm` packages and `SHA256SUMS`, checks the
packages in containers, and publishes a GitHub pre-release.

Use the candidate as the daily binary, keeping the previous one:

```bash
cp ~/.local/bin/claudio ~/.local/bin/claudio.prev
gh release download v2.0.0-rc.1 --pattern claudio-linux-amd64 --output ~/.local/bin/claudio --clobber
chmod +x ~/.local/bin/claudio && claudio version
```

Roll back with `mv ~/.local/bin/claudio.prev ~/.local/bin/claudio`.

A problem found in the candidate is fixed on `main` through a pull
request and a new candidate is tagged (`-rc.2`).

## Final release

When a candidate has been in use without regressions, tag the same commit:

```bash
git tag v2.0.0 v2.0.0-rc.1^{commit} && git push origin v2.0.0
```

Nothing is rebuilt by hand: the workflow builds the tagged commit again
and publishes it as a release.

## Arch / Manjaro

`packaging/aur/claudio-git` builds from `main` and stamps the binary with
the package version. After a release, regenerate `.SRCINFO`
(`makepkg --printsrcinfo > .SRCINFO`) and push to the AUR repository.

## What the version string means

| `claudio version` | Built by |
|---|---|
| `v2.0.0`, `v2.0.0-rc.1` | the release workflow, from a tag |
| `pr12-ab12cd3` | CI, for pull request 12 |
| `some-branch-ab12cd3`, `local-ab12cd3` | `make try` |
| `ab12cd3`, `ab12cd3-dirty` | `make build` in a checkout |
| `dev` | a plain `go build`; the smoke test rejects it |
