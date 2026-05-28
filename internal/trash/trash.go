package trash

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/matiri132/claudio/internal/domain"
)

// Entry is the on-disk metadata for a trashed session. Mirrored as meta.json
// next to transcript.jsonl.gz inside ~/.cache/claudio/trash/<uuid>/.
type Entry struct {
	SessionID      string    `json:"session_id"`
	OriginalPath   string    `json:"original_path"`
	ProjectEncoded string    `json:"project_encoded"`
	Title          string    `json:"title"`
	Cwd            string    `json:"cwd"`
	Model          string    `json:"model"`
	DeletedAt      time.Time `json:"deleted_at"`
	SizeBytes      int64     `json:"size_bytes"`
	Turns          int       `json:"turns"`
	// CompressedSize is filled at List() time from the gz file on disk; not
	// persisted in meta.json.
	CompressedSize int64 `json:"-"`
}

func Root() string {
	if v := os.Getenv("CLAUDIO_TRASH"); v != "" {
		return v
	}
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		h, _ := os.UserHomeDir()
		base = filepath.Join(h, ".cache")
	}
	return filepath.Join(base, "claudio", "trash")
}

// Send moves a session JSONL into the trash. Writes the gzipped transcript
// and meta.json first; only removes the original after both succeed. If the
// final unlink fails the session is left in both places — the user can
// always re-delete, but they will not have silently lost data.
func Send(s domain.SessionSummary) (Entry, error) {
	if s.FilePath == "" {
		return Entry{}, fmt.Errorf("session has no FilePath")
	}
	dir := filepath.Join(Root(), s.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Entry{}, err
	}
	if err := writeGzip(s.FilePath, filepath.Join(dir, "transcript.jsonl.gz")); err != nil {
		_ = os.RemoveAll(dir)
		return Entry{}, err
	}
	e := Entry{
		SessionID:      s.ID,
		OriginalPath:   s.FilePath,
		ProjectEncoded: s.ProjectEncoded,
		Title:          s.Title,
		Cwd:            s.Cwd,
		Model:          s.Model,
		DeletedAt:      time.Now().UTC(),
		SizeBytes:      s.SizeBytes,
		Turns:          s.Turns,
	}
	if err := writeMeta(filepath.Join(dir, "meta.json"), e); err != nil {
		_ = os.RemoveAll(dir)
		return Entry{}, err
	}
	if err := os.Remove(s.FilePath); err != nil {
		return e, fmt.Errorf("trashed copy written but removing original failed: %w", err)
	}
	return e, nil
}

// List returns all entries in the trash ordered by deletion time (newest first).
// Silently skips dirs without a readable meta.json so a half-broken trash
// doesn't break the listing.
func List() ([]Entry, error) {
	root := Root()
	dirEntries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Entry
	for _, d := range dirEntries {
		if !d.IsDir() {
			continue
		}
		metaPath := filepath.Join(root, d.Name(), "meta.json")
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var e Entry
		if err := json.Unmarshal(raw, &e); err != nil {
			continue
		}
		if fi, err := os.Stat(filepath.Join(root, d.Name(), "transcript.jsonl.gz")); err == nil {
			e.CompressedSize = fi.Size()
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].DeletedAt.After(out[j].DeletedAt)
	})
	return out, nil
}

// Restore decompresses a trashed transcript back to its original location.
// Refuses to overwrite an existing file at the destination so an already-
// resumed session can never be silently clobbered by a stale restore.
// Returns the destination path on success.
func Restore(sessionID string) (string, error) {
	dir := filepath.Join(Root(), sessionID)
	metaPath := filepath.Join(dir, "meta.json")
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return "", err
	}
	var e Entry
	if err := json.Unmarshal(raw, &e); err != nil {
		return "", err
	}
	if e.OriginalPath == "" {
		return "", fmt.Errorf("entry has no original_path; cannot restore")
	}
	if _, err := os.Stat(e.OriginalPath); err == nil {
		return "", fmt.Errorf("destination already exists: %s", e.OriginalPath)
	}
	if err := os.MkdirAll(filepath.Dir(e.OriginalPath), 0o755); err != nil {
		return "", err
	}
	if err := readGzip(filepath.Join(dir, "transcript.jsonl.gz"), e.OriginalPath); err != nil {
		return "", err
	}
	if err := os.RemoveAll(dir); err != nil {
		return e.OriginalPath, fmt.Errorf("restored but failed to clean trash dir: %w", err)
	}
	return e.OriginalPath, nil
}

func writeGzip(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	gw := gzip.NewWriter(out)
	if _, err := io.Copy(gw, in); err != nil {
		_ = gw.Close()
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := gw.Close(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func readGzip(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	gr, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	defer gr.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, gr); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func writeMeta(path string, e Entry) error {
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
