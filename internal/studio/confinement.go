// What this file does: Enforces GRAB-E401 workspace confinement for the active project and discovers read-only sibling *.progress directories while blocking *.stable and sensitive paths.
// What happens if deleted: grab current app loses path traversal protection, sibling project discovery, and read-only write isolation.
package studio

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"grab/internal/interpreter"
)

const maxStudioReadBytes = 4 * 1024 * 1024 // 4 MiB

// ProjectRef describes either the active writable workspace or a read-only sibling *.progress workspace.
type ProjectRef struct {
	Name     string `json:"name"`
	Root     string `json:"root"`
	ReadOnly bool   `json:"read_only"`
	Active   bool   `json:"active"`
}

// Workspace holds the canonicalized active project root and permitted read-only sibling *.progress roots.
type Workspace struct {
	Active   ProjectRef   `json:"active"`
	Siblings []ProjectRef `json:"siblings"`
}

// NewWorkspace canonicalizes activeDir and discovers permitted read-only sibling *.progress directories.
// Any *.stable path is strictly excluded and rejected under GRAB-E401.
func NewWorkspace(activeDir string, explicitSiblings []string) (*Workspace, error) {
	rawDir := strings.TrimSpace(activeDir)
	if rawDir == "" {
		rawDir = "."
	}
	if strings.ContainsRune(rawDir, '\x00') {
		return nil, fmt.Errorf("GRAB-E401: invalid workspace path")
	}
	absActive, err := filepath.Abs(rawDir)
	if err != nil {
		return nil, fmt.Errorf("GRAB-E401: invalid workspace path: %w", err)
	}
	realActive, err := filepath.EvalSymlinks(absActive)
	if err != nil {
		return nil, fmt.Errorf("GRAB-E401: workspace directory does not exist: %w", err)
	}
	st, err := os.Stat(realActive)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("GRAB-E401: workspace must be an existing directory")
	}
	if isStableProjectName(filepath.Base(realActive)) {
		return nil, fmt.Errorf("GRAB-E401: *.stable repositories cannot be opened in studio")
	}

	ws := &Workspace{
		Active: ProjectRef{
			Name:     filepath.Base(realActive),
			Root:     realActive,
			ReadOnly: false,
			Active:   true,
		},
	}

	seenRoots := map[string]bool{strings.ToLower(realActive): true}
	var siblings []ProjectRef

	addSibling := func(candidate string) error {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			return nil
		}
		if strings.ContainsRune(trimmed, '\x00') {
			return fmt.Errorf("GRAB-E401: invalid sibling path")
		}
		absSib, err := filepath.Abs(trimmed)
		if err != nil {
			return nil
		}
		realSib, err := filepath.EvalSymlinks(absSib)
		if err != nil {
			return nil
		}
		info, err := os.Stat(realSib)
		if err != nil || !info.IsDir() {
			return nil
		}
		name := filepath.Base(realSib)
		if isStableProjectName(name) {
			return fmt.Errorf("GRAB-E401: *.stable repositories are strictly excluded (%s)", name)
		}
		if !strings.HasSuffix(strings.ToLower(name), ".progress") {
			return nil
		}
		key := strings.ToLower(realSib)
		if seenRoots[key] {
			return nil
		}
		seenRoots[key] = true
		siblings = append(siblings, ProjectRef{
			Name:     name,
			Root:     realSib,
			ReadOnly: true,
			Active:   false,
		})
		return nil
	}

	if len(explicitSiblings) > 0 {
		for _, sib := range explicitSiblings {
			if err := addSibling(sib); err != nil {
				return nil, err
			}
		}
	} else {
		scanRoots := []string{filepath.Dir(realActive)}
		if runtime.GOOS == "windows" {
			scanRoots = append(scanRoots, `C:\Development`)
		} else {
			scanRoots = append(scanRoots, "/home/suallen/http")
		}
		for _, parent := range scanRoots {
			entries, err := os.ReadDir(parent)
			if err != nil {
				continue
			}
			for _, ent := range entries {
				if !ent.IsDir() {
					continue
				}
				name := ent.Name()
				if !strings.HasSuffix(strings.ToLower(name), ".progress") {
					continue
				}
				_ = addSibling(filepath.Join(parent, name))
			}
		}
	}

	sort.Slice(siblings, func(i, j int) bool {
		return strings.ToLower(siblings[i].Name) < strings.ToLower(siblings[j].Name)
	})
	ws.Siblings = siblings
	return ws, nil
}

func isStableProjectName(name string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(name)), ".stable")
}

func isSafeRelPath(rel string) error {
	trimmed := strings.TrimSpace(rel)
	if trimmed == "" || strings.ContainsRune(trimmed, '\x00') {
		return fmt.Errorf("GRAB-E401: empty or null path")
	}
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, "//") || filepath.IsAbs(trimmed) {
		return fmt.Errorf("GRAB-E401: absolute or UNC path %q is denied", rel)
	}
	if interpreter.HasBlockedSegments(trimmed) {
		return fmt.Errorf("GRAB-E401: access to sensitive or parent-traversal path %q is denied", rel)
	}
	for _, seg := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' }) {
		if isStableProjectName(seg) || strings.EqualFold(seg, "node_modules") {
			return fmt.Errorf("GRAB-E401: path segment %q is not accessible", seg)
		}
	}
	return nil
}

// ResolveRead resolves a relative path for read-only inspection inside either the active project
// or an explicitly discovered sibling *.progress project.
func (w *Workspace) ResolveRead(scope, repo, relPath string) (absPath string, cleanRel string, proj ProjectRef, err error) {
	if err := isSafeRelPath(relPath); err != nil {
		return "", "", ProjectRef{}, err
	}
	targetProj, err := w.selectReadProject(scope, repo)
	if err != nil {
		return "", "", ProjectRef{}, err
	}
	return resolveUnderRoot(targetProj, relPath, false)
}

// ResolveWrite resolves a relative path strictly inside the active project root.
// Any attempt to write to a sibling repository or outside the active project fails closed with GRAB-E401.
func (w *Workspace) ResolveWrite(scope, repo, relPath string) (absPath string, cleanRel string, err error) {
	cleanScope := strings.ToLower(strings.TrimSpace(scope))
	cleanRepo := strings.TrimSpace(repo)
	if cleanScope != "" && cleanScope != "active" {
		return "", "", fmt.Errorf("GRAB-E401: write denied — sibling project %q is strictly read-only", cleanRepo)
	}
	if cleanRepo != "" && !strings.EqualFold(cleanRepo, w.Active.Name) {
		return "", "", fmt.Errorf("GRAB-E401: write denied — target repository %q is outside active workspace", cleanRepo)
	}
	if err := isSafeRelPath(relPath); err != nil {
		return "", "", err
	}
	abs, clean, _, err := resolveUnderRoot(w.Active, relPath, true)
	return abs, clean, err
}

func (w *Workspace) selectReadProject(scope, repo string) (ProjectRef, error) {
	cleanScope := strings.ToLower(strings.TrimSpace(scope))
	cleanRepo := strings.TrimSpace(repo)
	if cleanScope == "" || cleanScope == "active" {
		if cleanRepo == "" || strings.EqualFold(cleanRepo, w.Active.Name) {
			return w.Active, nil
		}
	}
	if cleanScope == "sibling" || (cleanScope == "" && cleanRepo != "") {
		if isStableProjectName(cleanRepo) {
			return ProjectRef{}, fmt.Errorf("GRAB-E401: *.stable repositories are strictly blocked")
		}
		for _, sib := range w.Siblings {
			if strings.EqualFold(sib.Name, cleanRepo) {
				return sib, nil
			}
		}
		return ProjectRef{}, fmt.Errorf("GRAB-E401: sibling project %q is not in permitted *.progress scope", cleanRepo)
	}
	return ProjectRef{}, fmt.Errorf("GRAB-E401: invalid scope %q", scope)
}

func resolveUnderRoot(proj ProjectRef, relPath string, allowMissing bool) (string, string, ProjectRef, error) {
	candidate := filepath.Join(proj.Root, filepath.FromSlash(strings.TrimSpace(relPath)))
	absCandidate, err := filepath.Abs(candidate)
	if err != nil {
		return "", "", proj, fmt.Errorf("GRAB-E401: invalid path %q", relPath)
	}
	realTarget, err := interpreter.EvalExistingSymlinks(absCandidate)
	if err != nil {
		return "", "", proj, fmt.Errorf("GRAB-E401: path %q cannot be resolved", relPath)
	}
	if !interpreter.IsPathWithinRoot(realTarget, proj.Root) || realTarget == proj.Root {
		return "", "", proj, fmt.Errorf("GRAB-E401: path %q escapes project root", relPath)
	}
	rel, err := filepath.Rel(proj.Root, realTarget)
	if err != nil || rel == "." {
		return "", "", proj, fmt.Errorf("GRAB-E401: invalid relative path %q", relPath)
	}
	slashRel := filepath.ToSlash(rel)
	st, statErr := os.Stat(realTarget)
	if statErr != nil {
		if !allowMissing || !os.IsNotExist(statErr) {
			return "", "", proj, fmt.Errorf("GRAB-E401: file %q not accessible: %w", slashRel, statErr)
		}
	} else {
		if !st.Mode().IsRegular() {
			return "", "", proj, fmt.Errorf("GRAB-E401: %q is not a regular file", slashRel)
		}
		if st.Size() > maxStudioReadBytes {
			return "", "", proj, fmt.Errorf("GRAB-E401: %q exceeds 4 MiB read limit", slashRel)
		}
	}
	return realTarget, slashRel, proj, nil
}

func readBoundedStudioFile(absPath string) ([]byte, error) {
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
	if st.Size() > maxStudioReadBytes {
		return nil, fmt.Errorf("GRAB-E401: file exceeds 4 MiB read limit")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStudioReadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxStudioReadBytes {
		return nil, fmt.Errorf("GRAB-E401: file exceeds 4 MiB read limit")
	}
	return data, nil
}
