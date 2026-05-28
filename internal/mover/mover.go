package mover

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/matiri132/claudio/internal/claudefs"
	"github.com/matiri132/claudio/internal/domain"
)

// EncodeCwd produces the project-directory name Claude Code uses under
// ~/.claude/projects/ for a given absolute cwd. The transformation is the
// inverse of the one in claudefs/discover.go: each '/' becomes '-'.
//
// This encoding is lossy (a real '-' in a path collides with the separator)
// but matches what Claude actually writes to disk, which is the only thing
// that matters for resume to find the transcript later.
func EncodeCwd(cwd string) string {
	if cwd == "" {
		return ""
	}
	return strings.ReplaceAll(cwd, "/", "-")
}

// Move relocates a session's transcript to a new cwd. It rewrites the `cwd`
// field of every JSONL entry that carries one so the parser (and Claude
// itself, if it ever re-reads cwd from the transcript) sees the new path.
//
// Steps, in order, so a partial failure never destroys data:
//   1. Validate source, destination, and that we're not a no-op
//   2. Create the new project dir under ~/.claude/projects/
//   3. Stream the source line-by-line, rewriting cwd, into the new path
//   4. Remove the source
//
// If step 4 fails, both copies exist on disk — preferable to a half-moved
// session. The returned path is the new transcript location.
func Move(s domain.SessionSummary, newCwd string) (string, error) {
	if s.FilePath == "" {
		return "", errors.New("session has no source file path")
	}
	if newCwd == "" {
		return "", errors.New("destination cwd is empty")
	}
	if newCwd == s.Cwd {
		return "", errors.New("destination is the same as the source")
	}
	if fi, err := os.Stat(newCwd); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("destination %q is not an existing directory", newCwd)
	}
	if _, err := os.Stat(s.FilePath); err != nil {
		return "", fmt.Errorf("source transcript missing: %w", err)
	}

	projectsRoot := claudefs.ProjectsRoot()
	newDir := filepath.Join(projectsRoot, EncodeCwd(newCwd))
	newPath := filepath.Join(newDir, s.ID+".jsonl")

	if newPath == s.FilePath {
		return "", errors.New("source and destination resolve to the same path")
	}
	if _, err := os.Stat(newPath); err == nil {
		return "", fmt.Errorf("destination transcript already exists: %s", newPath)
	}

	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return "", fmt.Errorf("create destination dir: %w", err)
	}

	if err := rewriteCwd(s.FilePath, newPath, newCwd); err != nil {
		_ = os.Remove(newPath)
		return "", err
	}

	if err := os.Remove(s.FilePath); err != nil {
		return newPath, fmt.Errorf("moved transcript written but removing source failed: %w", err)
	}
	return newPath, nil
}

// rewriteCwd streams src into dst rewriting any "cwd" key it finds on each
// JSON line. Lines that don't parse as JSON or that lack a "cwd" key pass
// through unchanged so we don't corrupt anything we don't understand.
func rewriteCwd(srcPath, dstPath, newCwd string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer dst.Close()

	scanner := bufio.NewScanner(src)
	scanner.Buffer(make([]byte, 0, 1<<20), 32<<20)

	writer := bufio.NewWriter(dst)
	for scanner.Scan() {
		line := scanner.Bytes()
		out := maybeRewriteCwd(line, newCwd)
		if _, err := writer.Write(out); err != nil {
			return err
		}
		if err := writer.WriteByte('\n'); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return writer.Flush()
}

// maybeRewriteCwd returns line unchanged if it's not a JSON object with a
// "cwd" field, otherwise returns a re-serialized line with cwd replaced.
// Key order is not preserved in the rewritten form (Go's map iteration).
func maybeRewriteCwd(line []byte, newCwd string) []byte {
	trim := strings.TrimSpace(string(line))
	if trim == "" || trim[0] != '{' {
		return line
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(line, &obj); err != nil {
		return line
	}
	if _, ok := obj["cwd"]; !ok {
		return line
	}
	encoded, err := json.Marshal(newCwd)
	if err != nil {
		return line
	}
	obj["cwd"] = encoded
	rewritten, err := json.Marshal(obj)
	if err != nil {
		return line
	}
	return rewritten
}
