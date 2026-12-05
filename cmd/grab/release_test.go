// What this file does: Tests `grab release check` SHA256SUMS.txt verification and `dist/verify-*` exclusion.
// What happens if deleted: Regressions in `grab release check` checksum validation or `verify-*` filtering would go undetected.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"grab/internal/doctor"
)

func TestCheckReleaseDir_IgnoresVerifyAndVerifiesChecksums(t *testing.T) {
	distDir := t.TempDir()
	verifyDir := filepath.Join(distDir, "verify-169-scratch")
	if err := os.MkdirAll(verifyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	relDir := filepath.Join(distDir, "v1.6.9-devtools")
	if err := os.MkdirAll(relDir, 0o755); err != nil {
		t.Fatal(err)
	}

	payload := []byte("grab-release-artifact")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	if err := os.WriteFile(filepath.Join(relDir, "artifact.zip"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(relDir, "SHA256SUMS.txt"), []byte(hexSum+"  artifact.zip\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := checkReleaseDir(distDir, "1.6.9", doctor.Options{})
	if err != nil {
		t.Fatalf("checkReleaseDir failed: %v", err)
	}
	if res.ReleaseDir != relDir {
		t.Fatalf("expected release dir %s, got %s", relDir, res.ReleaseDir)
	}
	if res.Verified != 1 {
		t.Fatalf("expected 1 verified file, got %d", res.Verified)
	}
	if len(res.IgnoredDirs) != 1 || res.IgnoredDirs[0] != "verify-169-scratch" {
		t.Fatalf("expected verify-169-scratch to be ignored, got %v", res.IgnoredDirs)
	}
}
