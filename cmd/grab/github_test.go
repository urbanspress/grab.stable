// What this file does: Tests the `grab github audit` CLI handler, JSON output, and `--pdf` export to `specifications/GITHUB-COSMETIC-AUDIT.pdf`.
// What happens if deleted: Regressions in `grab github audit` CLI flag handling or PDF export wiring would go undetected.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"grab/internal/ghaudit"
)

type cliMockRunner struct {
	responses map[string]string
}

func (m *cliMockRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	key := strings.Join(args, " ")
	resp, ok := m.responses[key]
	if !ok {
		return nil, fmt.Errorf("unexpected command: %s", key)
	}
	return []byte(resp), nil
}

func TestRunGitHubAudit_PDFAndJSON(t *testing.T) {
	tmpDir := t.TempDir()
	readmeB64 := base64.StdEncoding.EncodeToString([]byte("# Grab v1.6.9\n## Features\n- Fast\n- Clean\n"))
	treeJSON, _ := json.Marshal(map[string]any{
		"tree": []map[string]string{{"path": "README.md", "type": "blob"}},
	})
	releasesJSON, _ := json.Marshal([]ghaudit.ReleaseInfo{
		{
			TagName: "v1.6.9",
			Name:    "v1.6.9 — Polish",
			Body:    "## Highlights\n- Clean release",
			Assets: []ghaudit.AssetInfo{
				{Name: "grab.exe", Size: 1024},
				{Name: "SHA256SUMS.txt", Size: 64},
			},
		},
	})
	reposJSON := `[{"name":"grab.progress","description":"GRAB runtime","repositoryTopics":[{"name":"go"}],"url":"https://github.com/urbanspress/grab.progress","isArchived":false,"isFork":false,"defaultBranchRef":{"name":"main"}},{"name":"grab.stable","description":"GRAB stable","repositoryTopics":[{"name":"go"}],"url":"https://github.com/urbanspress/grab.stable","isArchived":false,"isFork":false,"defaultBranchRef":{"name":"main"}}]`

	runner := &cliMockRunner{
		responses: map[string]string{
			"repo list urbanspress --limit 100 --json name,description,repositoryTopics,url,isArchived,isFork,defaultBranchRef": reposJSON,
			"api repos/urbanspress/grab.progress/readme":                     fmt.Sprintf(`{"content":%q,"encoding":"base64"}`, readmeB64),
			"api repos/urbanspress/grab.progress/git/trees/main?recursive=1": string(treeJSON),
			"api repos/urbanspress/grab.progress/releases?per_page=30":       string(releasesJSON),
			"api repos/urbanspress/grab.stable/readme":                       fmt.Sprintf(`{"content":%q,"encoding":"base64"}`, readmeB64),
			"api repos/urbanspress/grab.stable/git/trees/main?recursive=1":   string(treeJSON),
			"api repos/urbanspress/grab.stable/releases?per_page=30":         string(releasesJSON),
		},
	}

	var stdout, stderr bytes.Buffer
	code := runGitHubWithRunner(
		context.Background(),
		[]string{"audit", "--dir", tmpDir, "--pdf", "--json"},
		&stdout,
		&stderr,
		runner,
	)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}

	pdfPath := filepath.Join(tmpDir, "specifications", "GITHUB-COSMETIC-AUDIT.pdf")
	rawPDF, err := os.ReadFile(pdfPath)
	if err != nil {
		t.Fatalf("expected PDF at %s: %v", pdfPath, err)
	}
	if !strings.HasPrefix(string(rawPDF), "%PDF-") {
		t.Fatalf("expected valid PDF header, got %q", string(rawPDF[:min(len(rawPDF), 16)]))
	}

	var parsed struct {
		PortfolioScore int    `json:"portfolio_score"`
		RepoCount      int    `json:"repo_count"`
		PDFPath        string `json:"pdf_path"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid JSON output: %v\n%s", err, stdout.String())
	}
	if parsed.PortfolioScore != 100 || parsed.RepoCount != 2 {
		t.Fatalf("expected 100 score and 2 repos, got %+v", parsed)
	}
}
