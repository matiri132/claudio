# Claude transcript fixtures

Hand-written JSONL transcripts in the shape Claude Code 2.1.332 writes under
`~/.claude/projects/<encoded-cwd>/<session-id>.jsonl`. Every name, path and
ticket here is fictional. Never copy a real transcript into this directory.

| Session | Bucket | Covers |
|---|---|---|
| `1111…` | `-home-u-acme-api` | Write / Edit / MultiEdit / Bash tool calls, a failed Write, thinking, one message split over two lines (same `message.id`), a sidechain line, a `<synthetic>` turn, a malformed line, an interruption, `/rename` (`custom-title`, `agent-name`) |
| `2222…` | `-home-u-acme-api` | First `cwd` is a subdirectory; the launch directory must win |
| `3333…` | `-home-u-initech-web` | No title, `NotebookEdit` |

Golden outputs live next to the tests that read them. Regenerate with
`go test ./... -update` and review the diff before committing.
