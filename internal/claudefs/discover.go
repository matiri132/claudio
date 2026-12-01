package claudefs

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/matiri132/claudio/internal/pathutil"
)

func ProjectsRoot() string {
	if v := os.Getenv("CLAUDIO_PROJECTS_ROOT"); v != "" {
		return v
	}
	return filepath.Join(pathutil.ClaudeDir(), "projects")
}

func ListJSONLs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		projDir := filepath.Join(root, e.Name())
		inner, err := os.ReadDir(projDir)
		if err != nil {
			continue
		}
		for _, f := range inner {
			if !f.IsDir() && strings.HasSuffix(f.Name(), ".jsonl") {
				files = append(files, filepath.Join(projDir, f.Name()))
			}
		}
	}
	return files, nil
}

// DecodeProjectDir best-effort: "-home-mxchxdx-git-yalo" -> "/home/mxchxdx/git/yalo".
// Lossy when original paths contain hyphens; acceptable for display.
func DecodeProjectDir(encoded string) string {
	if encoded == "" {
		return ""
	}
	return strings.ReplaceAll(encoded, "-", "/")
}

// EncodeProjectDir maps an absolute path to Claude's project-bucket
// directory name by replacing slashes with dashes
// ("/home/user/proj" -> "-home-user-proj"). This direction is lossless
// (unlike DecodeProjectDir), so it's the reliable way to test whether a
// given cwd is the one Claude used to bucket a session — which is what
// `claude --resume <id>` keys off of.
func EncodeProjectDir(path string) string {
	return strings.ReplaceAll(path, "/", "-")
}
