// What this file does: Creates pre-mutation SHA-256 backup snapshot bundles inside storage/snapshots/ and performs atomic file saves and verified restores.
// What happens if deleted: File saves from grab current app lose pre-mutation SHA-256 rollback protection and atomic writes.
package studio

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"grab/internal/interpreter"
)

const snapshotFormatVersion = "grex-sha256-v1"

var snapshotIDRe = regexp.MustCompile(`^snap_[0-9]+_[a-f0-9]+$`)

// SnapshotFileRecord records the pre- and post-mutation SHA-256 digests of one saved file.
type SnapshotFileRecord struct {
	RelPath    string `json:"rel_path"`
	Existed    bool   `json:"existed"`
	PreSHA256  string `json:"pre_sha256"`
	PostSHA256 string `json:"post_sha256"`
}

// SnapshotManifest matches Urbanspress's shared SHA-256 undo snapshot bundle contract.
type SnapshotManifest struct {
	Format       string               `json:"format"`
	SnapshotID   string               `json:"snapshot_id"`
	Summary      string               `json:"summary"`
	CreatedAtMS  int64                `json:"created_at_ms"`
	Files        []SnapshotFileRecord `json:"files"`
	BundleSHA256 string               `json:"bundle_sha256"`
}

// SaveWithSnapshot atomically writes nextBytes to relPath inside ws.Active after recording
// a digest-verified pre-mutation SHA-256 snapshot bundle in storage/snapshots/.
func SaveWithSnapshot(ws *Workspace, relPath string, nextBytes []byte, summary string) (*SnapshotManifest, string, error) {
	absTarget, cleanRel, err := ws.ResolveWrite("active", "", relPath)
	if err != nil {
		return nil, "", err
	}

	var preBytes []byte
	existed := false
	if raw, err := os.ReadFile(absTarget); err == nil {
		preBytes = raw
		existed = true
	} else if !os.IsNotExist(err) {
		return nil, "", fmt.Errorf("read existing %s: %w", cleanRel, err)
	}

	preSum := sha256Hex(preBytes)
	postSum := sha256Hex(nextBytes)

	nowMS := time.Now().UTC().UnixMilli()
	var randBuf [4]byte
	_, _ = rand.Read(randBuf[:])
	snapID := fmt.Sprintf("snap_%d_%s", nowMS, hex.EncodeToString(randBuf[:]))

	snapDir := filepath.Join(ws.Active.Root, "storage", "snapshots", snapID)
	filesDir := filepath.Join(snapDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return nil, "", fmt.Errorf("create snapshot directory: %w", err)
	}

	if existed {
		backupPath := filepath.Join(filesDir, filepath.FromSlash(cleanRel))
		if err := os.MkdirAll(filepath.Dir(backupPath), 0o755); err != nil {
			return nil, "", err
		}
		if err := WriteFileAtomic(backupPath, preBytes); err != nil {
			return nil, "", err
		}
	}

	if strings.TrimSpace(summary) == "" {
		summary = "Saved " + cleanRel
	}
	manifest := SnapshotManifest{
		Format:      snapshotFormatVersion,
		SnapshotID:  snapID,
		Summary:     summary,
		CreatedAtMS: nowMS,
		Files: []SnapshotFileRecord{
			{
				RelPath:    cleanRel,
				Existed:    existed,
				PreSHA256:  preSum,
				PostSHA256: postSum,
			},
		},
	}
	manifest.BundleSHA256 = computeBundleDigest(manifest)

	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, "", err
	}
	if err := WriteFileAtomic(filepath.Join(snapDir, "manifest.json"), manifestBytes); err != nil {
		return nil, "", err
	}

	if err := os.MkdirAll(filepath.Dir(absTarget), 0o755); err != nil {
		return nil, "", err
	}
	if err := WriteFileAtomic(absTarget, nextBytes); err != nil {
		return nil, "", err
	}
	return &manifest, postSum, nil
}

// ListSnapshots returns all SHA-256 snapshot manifests stored in storage/snapshots/, newest first.
func ListSnapshots(activeRoot string) ([]SnapshotManifest, error) {
	baseDir := filepath.Join(activeRoot, "storage", "snapshots")
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []SnapshotManifest{}, nil
		}
		return nil, err
	}
	var out []SnapshotManifest
	for _, ent := range entries {
		if !ent.IsDir() || !snapshotIDRe.MatchString(ent.Name()) {
			continue
		}
		raw, err := readBoundedStudioFile(filepath.Join(baseDir, ent.Name(), "manifest.json"))
		if err != nil {
			continue
		}
		var m SnapshotManifest
		if json.Unmarshal(raw, &m) == nil && m.SnapshotID == ent.Name() {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAtMS > out[j].CreatedAtMS
	})
	return out, nil
}

// RestoreSnapshot verifies bundle_sha256 and per-file pre_sha256 digests before atomically restoring pre-mutation file bytes.
func RestoreSnapshot(ws *Workspace, snapshotID string) (*SnapshotManifest, error) {
	cleanID := strings.TrimSpace(snapshotID)
	if !snapshotIDRe.MatchString(cleanID) {
		return nil, fmt.Errorf("GRAB-E401: invalid snapshot id %q", snapshotID)
	}
	snapDir := filepath.Join(ws.Active.Root, "storage", "snapshots", cleanID)
	realSnapDir, err := interpreter.EvalExistingSymlinks(snapDir)
	if err != nil || !interpreter.IsPathWithinRoot(realSnapDir, ws.Active.Root) {
		return nil, fmt.Errorf("GRAB-E401: snapshot %q not found inside active workspace", cleanID)
	}

	rawManifest, err := readBoundedStudioFile(filepath.Join(realSnapDir, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("snapshot manifest unreadable: %w", err)
	}
	var manifest SnapshotManifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return nil, fmt.Errorf("corrupt snapshot manifest: %w", err)
	}
	expectedBundle := computeBundleDigest(manifest)
	if manifest.BundleSHA256 != expectedBundle {
		return nil, fmt.Errorf("snapshot bundle_sha256 verification failed (expected %s, got %s)", expectedBundle, manifest.BundleSHA256)
	}

	for _, rec := range manifest.Files {
		absTarget, _, err := ws.ResolveWrite("active", "", rec.RelPath)
		if err != nil {
			return nil, err
		}
		if !rec.Existed {
			if err := os.Remove(absTarget); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
			continue
		}
		backupPath := filepath.Join(realSnapDir, "files", filepath.FromSlash(rec.RelPath))
		backupBytes, err := readBoundedStudioFile(backupPath)
		if err != nil {
			return nil, fmt.Errorf("snapshot backup file missing for %s: %w", rec.RelPath, err)
		}
		if sha256Hex(backupBytes) != rec.PreSHA256 {
			return nil, fmt.Errorf("snapshot pre_sha256 mismatch for %s", rec.RelPath)
		}
		if err := WriteFileAtomic(absTarget, backupBytes); err != nil {
			return nil, err
		}
	}
	return &manifest, nil
}

// WriteFileAtomic writes data to a temporary file in the target directory and atomically renames it into place.
func WriteFileAtomic(absPath string, data []byte) error {
	dir := filepath.Dir(absPath)
	tmp, err := os.CreateTemp(dir, ".studio-atomic-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, absPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func computeBundleDigest(m SnapshotManifest) string {
	core := struct {
		Format      string               `json:"format"`
		SnapshotID  string               `json:"snapshot_id"`
		Summary     string               `json:"summary"`
		CreatedAtMS int64                `json:"created_at_ms"`
		Files       []SnapshotFileRecord `json:"files"`
	}{
		Format:      m.Format,
		SnapshotID:  m.SnapshotID,
		Summary:     m.Summary,
		CreatedAtMS: m.CreatedAtMS,
		Files:       m.Files,
	}
	b, _ := json.Marshal(core)
	return sha256Hex(b)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
