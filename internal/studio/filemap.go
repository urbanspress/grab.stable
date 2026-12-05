// What this file does: Indexes the active project and read-only sibling *.progress trees and extracts plain-English What-this-file-does / What-happens-if-deleted summaries.
// What happens if deleted: The File & Folder Map tab in grab current app cannot browse files, view header summaries, or switch to read-only sibling references.
package studio

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"grab/internal/interpreter"
)

const (
	maxFileMapEntries = 800
	maxFileMapDepth   = 8
)

// FileNode represents a file or folder entry in the Studio File Map.
type FileNode struct {
	Name       string      `json:"name"`
	RelPath    string      `json:"rel_path"`
	Kind       string      `json:"kind"` // "dir" | "file"
	Ext        string      `json:"ext,omitempty"`
	SizeBytes  int64       `json:"size_bytes,omitempty"`
	WhatItDoes string      `json:"what_it_does,omitempty"`
	IfDeleted  string      `json:"if_deleted,omitempty"`
	ReadOnly   bool        `json:"read_only"`
	Children   []*FileNode `json:"children,omitempty"`
}

// FileMapReport is the JSON payload for GET /api/app/file-map.
type FileMapReport struct {
	Active   ProjectTree   `json:"active"`
	Siblings []ProjectTree `json:"siblings"`
}

// ProjectTree holds the hierarchical tree and flat file list for a single project.
type ProjectTree struct {
	Project ProjectRef  `json:"project"`
	Root    *FileNode   `json:"root"`
	Files   []*FileNode `json:"files"`
}

// FileDetail is returned by GET /api/app/file.
type FileDetail struct {
	Scope      string          `json:"scope"`
	Repo       string          `json:"repo"`
	RelPath    string          `json:"rel_path"`
	ReadOnly   bool            `json:"read_only"`
	SHA256     string          `json:"sha256"`
	SizeBytes  int64           `json:"size_bytes"`
	Ext        string          `json:"ext"`
	WhatItDoes string          `json:"what_it_does"`
	IfDeleted  string          `json:"if_deleted"`
	Content    string          `json:"content"`
	Landmarks  []TemplateNode  `json:"landmarks,omitempty"`
}

// BuildFileMap walks the active project and all permitted sibling *.progress directories.
func BuildFileMap(ws *Workspace) (*FileMapReport, error) {
	activeTree, err := scanProjectTree(ws.Active)
	if err != nil {
		return nil, err
	}
	report := &FileMapReport{
		Active:   activeTree,
		Siblings: make([]ProjectTree, 0, len(ws.Siblings)),
	}
	for _, sib := range ws.Siblings {
		stree, err := scanProjectTree(sib)
		if err != nil {
			continue
		}
		report.Siblings = append(report.Siblings, stree)
	}
	return report, nil
}

func scanProjectTree(proj ProjectRef) (ProjectTree, error) {
	rootNode := &FileNode{
		Name:     proj.Name,
		RelPath:  "",
		Kind:     "dir",
		ReadOnly: proj.ReadOnly,
	}
	dirIndex := map[string]*FileNode{"": rootNode}
	var flatFiles []*FileNode
	count := 0

	_ = filepath.WalkDir(proj.Root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == proj.Root {
			return nil
		}
		name := d.Name()
		if interpreter.IsSensitiveSegment(name) || isStableProjectName(name) || name == "node_modules" || name == ".codex" || name == "__pycache__" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(proj.Root, path)
		if err != nil {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		depth := strings.Count(slashRel, "/") + 1
		if depth > maxFileMapDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		count++
		if count > maxFileMapEntries {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return fs.SkipAll
		}

		parentRel := filepath.ToSlash(filepath.Dir(rel))
		if parentRel == "." {
			parentRel = ""
		}
		parentNode := dirIndex[parentRel]
		if parentNode == nil {
			parentNode = rootNode
		}

		if d.IsDir() {
			node := &FileNode{
				Name:     name,
				RelPath:  slashRel,
				Kind:     "dir",
				ReadOnly: proj.ReadOnly,
			}
			dirIndex[slashRel] = node
			parentNode.Children = append(parentNode.Children, node)
			return nil
		}

		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		what, ifDel := ExtractHeaderSummary(path, info.Size())
		ext := strings.ToLower(filepath.Ext(name))
		if strings.HasSuffix(strings.ToLower(name), ".grab.html") {
			ext = ".grab.html"
		}
		node := &FileNode{
			Name:       name,
			RelPath:    slashRel,
			Kind:       "file",
			Ext:        ext,
			SizeBytes:  info.Size(),
			WhatItDoes: what,
			IfDeleted:  ifDel,
			ReadOnly:   proj.ReadOnly,
		}
		parentNode.Children = append(parentNode.Children, node)
		flatFiles = append(flatFiles, node)
		return nil
	})

	sortFileTree(rootNode)
	sort.Slice(flatFiles, func(i, j int) bool {
		return flatFiles[i].RelPath < flatFiles[j].RelPath
	})
	return ProjectTree{
		Project: proj,
		Root:    rootNode,
		Files:   flatFiles,
	}, nil
}

func sortFileTree(node *FileNode) {
	if node == nil || len(node.Children) == 0 {
		return
	}
	sort.Slice(node.Children, func(i, j int) bool {
		a, b := node.Children[i], node.Children[j]
		if a.Kind != b.Kind {
			return a.Kind == "dir"
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	for _, ch := range node.Children {
		sortFileTree(ch)
	}
}

// ReadFileDetail reads a confined project file and returns content, SHA-256 digest, header summary, and template landmarks.
func ReadFileDetail(ws *Workspace, scope, repo, relPath string) (*FileDetail, error) {
	abs, cleanRel, proj, err := ws.ResolveRead(scope, repo, relPath)
	if err != nil {
		return nil, err
	}
	raw, err := readBoundedStudioFile(abs)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	what, ifDel := ExtractHeaderSummaryFromBytes(cleanRel, raw)
	ext := strings.ToLower(filepath.Ext(cleanRel))
	if strings.HasSuffix(strings.ToLower(cleanRel), ".grab.html") {
		ext = ".grab.html"
	}
	resolvedScope := "active"
	if proj.ReadOnly {
		resolvedScope = "sibling"
	}
	detail := &FileDetail{
		Scope:      resolvedScope,
		Repo:       proj.Name,
		RelPath:    cleanRel,
		ReadOnly:   proj.ReadOnly,
		SHA256:     hex.EncodeToString(sum[:]),
		SizeBytes:  int64(len(raw)),
		Ext:        ext,
		WhatItDoes: what,
		IfDeleted:  ifDel,
		Content:    string(raw),
	}
	if ext == ".grab.html" || ext == ".html" {
		if parsed, parseErr := ParseTemplateAST(string(raw)); parseErr == nil && parsed != nil {
			detail.Landmarks = parsed.Landmarks
		}
	}
	return detail, nil
}

// ExtractHeaderSummary reads the top 28 lines of a file to extract What-this-file-does and What-happens-if-deleted comments.
func ExtractHeaderSummary(absPath string, sizeBytes int64) (string, string) {
	if sizeBytes > maxStudioReadBytes || !isTextPreviewable(absPath) {
		return defaultSummaryForFile(filepath.Base(absPath))
	}
	f, err := os.Open(absPath)
	if err != nil {
		return defaultSummaryForFile(filepath.Base(absPath))
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	var lines []string
	for i := 0; i < 28 && scanner.Scan(); i++ {
		lines = append(lines, scanner.Text())
	}
	return parseHeaderSummaryLines(filepath.Base(absPath), lines)
}

// ExtractHeaderSummaryFromBytes extracts header summaries from an in-memory file buffer.
func ExtractHeaderSummaryFromBytes(relPath string, data []byte) (string, string) {
	if !isTextPreviewable(relPath) {
		return defaultSummaryForFile(filepath.Base(relPath))
	}
	lines := strings.SplitN(string(data), "\n", 29)
	if len(lines) > 28 {
		lines = lines[:28]
	}
	return parseHeaderSummaryLines(filepath.Base(relPath), lines)
}

func parseHeaderSummaryLines(baseName string, lines []string) (string, string) {
	var what, ifDeleted string
	var docComment []string

	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.EqualFold(line, "<!doctype html>") || line == "/**" || line == "/*" || line == "*/" || line == "<!--" || line == "-->" {
			continue
		}
		cleaned := trimCommentPrefix(line)
		lower := strings.ToLower(cleaned)
		switch {
		case strings.HasPrefix(lower, "what this file does:"):
			what = strings.TrimSpace(cleaned[len("what this file does:"):])
		case strings.HasPrefix(lower, "what happens if deleted:"):
			ifDeleted = strings.TrimSpace(cleaned[len("what happens if deleted:"):])
		case strings.HasPrefix(lower, "removing it "):
			if ifDeleted == "" {
				ifDeleted = strings.TrimSpace(cleaned)
			}
		case line != cleaned && cleaned != "":
			docComment = append(docComment, cleaned)
		case strings.HasPrefix(line, "# ") && len(docComment) == 0:
			docComment = append(docComment, strings.TrimSpace(strings.TrimPrefix(line, "# ")))
		}
	}

	if what == "" && len(docComment) > 0 {
		what = docComment[0]
		if ifDeleted == "" && len(docComment) > 1 && strings.Contains(strings.ToLower(docComment[1]), "remov") {
			ifDeleted = docComment[1]
		}
	}
	if what == "" || ifDeleted == "" {
		defWhat, defDel := defaultSummaryForFile(baseName)
		if what == "" {
			what = defWhat
		}
		if ifDeleted == "" {
			ifDeleted = defDel
		}
	}
	return what, ifDeleted
}

func trimCommentPrefix(line string) string {
	s := strings.TrimSpace(line)
	for _, prefix := range []string{"//", "/*", "<!--", "#", "*", "--"} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimSpace(strings.TrimPrefix(s, prefix))
			break
		}
	}
	s = strings.TrimSpace(strings.TrimSuffix(s, "*/"))
	s = strings.TrimSpace(strings.TrimSuffix(s, "-->"))
	return s
}

func isTextPreviewable(path string) bool {
	lower := strings.ToLower(path)
	for _, ext := range []string{".go", ".grab", ".html", ".css", ".js", ".json", ".sql", ".md", ".txt", ".yml", ".yaml", ".toml", ".svg"} {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

func defaultSummaryForFile(baseName string) (string, string) {
	lower := strings.ToLower(baseName)
	switch {
	case strings.HasSuffix(lower, ".grab.html"):
		return "GRAB semantic HTML5 template (" + baseName + ").", "Routes rendering this template will fail to render."
	case strings.HasSuffix(lower, ".grab"):
		return "GRAB program or route module (" + baseName + ").", "Declared routes, helpers, or migrations in this file become unavailable."
	case lower == "tokens.css":
		return "Design system CSS custom properties (--grex-*) for Light and Dark modes.", "Studio and site themes lose color, typography, and spacing variables."
	case lower == "builder.css":
		return "Compiled reusable .grex-c-* utility and state CSS rules.", "Components using .grex-c-* classes lose custom visual styling."
	case strings.HasSuffix(lower, ".sql"):
		return "Database schema migration or seed SQL script (" + baseName + ").", "Database schema setup or rollback for this step will be missing."
	case strings.HasSuffix(lower, ".go"):
		return "Go source file (" + baseName + ").", "Go package compilation or tests depending on its symbols may fail."
	case strings.HasSuffix(lower, ".js"):
		return "JavaScript module (" + baseName + ").", "Browser runtime or interactive UI features from this module stop working."
	case strings.HasSuffix(lower, ".json"):
		return "Structured configuration or contract file (" + baseName + ").", "Tools reading this configuration lose their declared settings."
	default:
		return "Project asset (" + baseName + ").", "References to this file will be unresolved."
	}
}
