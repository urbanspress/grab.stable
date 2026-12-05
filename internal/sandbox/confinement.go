// What this file does: Enforces GRAB-E401 workspace confinement, bounded file reads, and atomic file writes across internal/sandbox.
// What happens if deleted: Stack inspection, sandbox dry-run verification, snapshot restore, and palette extraction lose path traversal and symlink security guards.
package sandbox

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"grab/internal/interpreter"
	"grab/internal/studio"
)

const maxSandboxReadBytes = 10 * 1024 * 1024 // 10 MiB

// ResolveWorkspaceRoot canonicalizes workspaceDir and rejects *.stable directories under GRAB-E401.
func ResolveWorkspaceRoot(workspaceDir string) (string, error) {
	ws := strings.TrimSpace(workspaceDir)
	if ws == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("GRAB-E401: unable to resolve workspace: %w", err)
		}
		ws = wd
	}
	if strings.ContainsRune(ws, '\x00') {
		return "", fmt.Errorf("GRAB-E401: invalid workspace path")
	}
	absWS, err := filepath.Abs(ws)
	if err != nil {
		return "", fmt.Errorf("GRAB-E401: invalid workspace path: %w", err)
	}
	realWS, err := filepath.EvalSymlinks(absWS)
	if err != nil {
		return "", fmt.Errorf("GRAB-E401: workspace does not exist: %w", err)
	}
	st, err := os.Stat(realWS)
	if err != nil || !st.IsDir() {
		return "", fmt.Errorf("GRAB-E401: workspace must be an existing directory")
	}
	if isStableName(filepath.Base(realWS)) {
		return "", fmt.Errorf("GRAB-E401: *.stable repositories are strictly forbidden")
	}
	return realWS, nil
}

// ResolveConfinedPath validates relPath inside workspaceRoot, blocking traversal, *.stable, .git/.env/.ssh, and escaping symlinks.
func ResolveConfinedPath(workspaceRoot, rawPath string, allowMissing bool) (absPath string, slashRel string, err error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || strings.ContainsRune(trimmed, '\x00') {
		return "", "", fmt.Errorf("GRAB-E401: empty or null path")
	}
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, "//") || filepath.IsAbs(trimmed) {
		return "", "", fmt.Errorf("GRAB-E401: absolute or UNC paths are not permitted (%q)", rawPath)
	}
	if interpreter.HasBlockedSegments(trimmed) {
		return "", "", fmt.Errorf("GRAB-E401: access to sensitive or parent-traversal path %q is denied", rawPath)
	}
	for _, seg := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' }) {
		if isStableName(seg) || strings.EqualFold(seg, "node_modules") {
			return "", "", fmt.Errorf("GRAB-E401: path segment %q is not accessible", seg)
		}
	}

	candidate := filepath.Join(workspaceRoot, filepath.FromSlash(trimmed))
	absCandidate, err := filepath.Abs(candidate)
	if err != nil {
		return "", "", fmt.Errorf("GRAB-E401: invalid path %q", rawPath)
	}
	realTarget, err := interpreter.EvalExistingSymlinks(absCandidate)
	if err != nil {
		return "", "", fmt.Errorf("GRAB-E401: path %q cannot be resolved", rawPath)
	}
	if !interpreter.IsPathWithinRoot(realTarget, workspaceRoot) || realTarget == workspaceRoot {
		return "", "", fmt.Errorf("GRAB-E401: path %q escapes workspace root", rawPath)
	}
	rel, err := filepath.Rel(workspaceRoot, realTarget)
	if err != nil || rel == "." {
		return "", "", fmt.Errorf("GRAB-E401: invalid workspace relative path %q", rawPath)
	}
	slashRel = filepath.ToSlash(rel)

	st, statErr := os.Stat(realTarget)
	if statErr != nil {
		if !allowMissing || !os.IsNotExist(statErr) {
			return "", "", fmt.Errorf("GRAB-E401: file %q not accessible: %w", slashRel, statErr)
		}
	} else {
		if !st.Mode().IsRegular() {
			return "", "", fmt.Errorf("GRAB-E401: %q is not a regular file", slashRel)
		}
		if st.Size() > maxSandboxReadBytes {
			return "", "", fmt.Errorf("GRAB-E401: %q exceeds 10 MiB read limit", slashRel)
		}
	}
	return realTarget, slashRel, nil
}

func readBoundedFile(absPath string) ([]byte, error) {
	f, err := os.Open(absPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("GRAB-E401: target is not a regular file")
	}
	if st.Size() > maxSandboxReadBytes {
		return nil, fmt.Errorf("GRAB-E401: file exceeds 10 MiB read limit")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSandboxReadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSandboxReadBytes {
		return nil, fmt.Errorf("GRAB-E401: file exceeds 10 MiB read limit")
	}
	return data, nil
}

func writeFileAtomic(absPath string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return err
	}
	return studio.WriteFileAtomic(absPath, data)
}

func isStableName(name string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(name)), ".stable")
}

func shouldSkipDir(name string) bool {
	return interpreter.IsSensitiveSegment(name) ||
		isStableName(name) ||
		strings.EqualFold(name, "node_modules") ||
		strings.EqualFold(name, ".codex") ||
		strings.EqualFold(name, "__pycache__") ||
		strings.EqualFold(name, "dist")
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
