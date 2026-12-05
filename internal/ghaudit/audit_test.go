// What this file does: Unit tests `internal/ghaudit` scorecard grading, stale-brand detection, broken README link detection, release asset validation, and read-only `gh` enforcement.
// What happens if deleted: Regressions in `grab github audit` scoring or read-only safety checks would go undetected.
package ghaudit

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type mockRunner struct {
	responses map[string]string
	errByKey  map[string]error
}

func (m *mockRunner) Run(_ context.Context, args ...string) ([]byte, error) {
	if err := validateReadOnlyArgs(args); err != nil {
		return nil, err
	}
	key := strings.Join(args, " ")
	if err, ok := m.errByKey[key]; ok {
		return nil, err
	}
	if resp, ok := m.responses[key]; ok {
		return []byte(resp), nil
	}
	return nil, fmt.Errorf("unexpected mock gh call: %s", key)
}

func TestGradeRepo_PerfectScore(t *testing.T) {
	in := RepoAuditInput{
		Repo: RepoInfo{
			Name:          "grab.progress",
			Description:   "Single-binary full-stack runtime and CLI.",
			Topics:        []string{"go", "grab", "runtime"},
			DefaultBranch: "main",
		},
		AllRepoSet: map[string]bool{
			"grab.progress": true,
			"grab.stable":   true,
		},
		HasReadme: true,
		Readme: `# GRAB (v1.6.9)

Latest release: v1.6.9

## Features
- Native runtime
- Single binary

See [Architecture](docs/arch.md), [Spec](specifications/spec.md), and [Changelog](CHANGELOG.md).
External [Site](https://example.com) and [Anchor](#features).
`,
		TreePaths: map[string]bool{
			"README.md":            true,
			"CHANGELOG.md":         true,
			"docs/arch.md":         true,
			"specifications/spec.md": true,
		},
		Releases: []ReleaseInfo{
			{
				TagName: "v1.6.9",
				Name:    "v1.6.9 — DevTools & Audit Polish",
				Body:    "## Highlights\n- Added `grab github audit`",
				Assets: []AssetInfo{
					{Name: "grab-windows-amd64.exe", Size: 102400},
					{Name: "SHA256SUMS.txt", Size: 256},
				},
			},
		},
	}

	got := GradeRepo(in)
	if got.Score != 100 || got.Grade != "A" {
		t.Fatalf("expected 100/A, got %d/%s (findings: %+v)", got.Score, got.Grade, got.Findings)
	}
	if got.PairStatus != "paired" {
		t.Fatalf("expected paired status, got %q", got.PairStatus)
	}
	if len(got.Findings) != 0 {
		t.Fatalf("expected 0 findings, got %+v", got.Findings)
	}
}

func TestGradeRepo_StaleBrandDetection(t *testing.T) {
	in := RepoAuditInput{
		Repo: RepoInfo{
			Name:        "app.progress",
			Description: "Built for Groxy Desk and grabman workflows.",
			Topics:      []string{"groxy-ai"},
		},
		AllRepoSet: map[string]bool{
			"app.progress": true,
			"app.stable":   true,
		},
		HasReadme: true,
		Readme:    "# App v1.0.0\n## Features\n- Groxy AI integration\n- Legacy grabman bridge\n",
		Releases: []ReleaseInfo{
			{
				TagName: "v1.0.0",
				Name:    "v1.0.0 Groxy Desk Edition",
				Body:    "## Notes\n- Initial release",
				Assets: []AssetInfo{
					{Name: "groxy-desk-setup.exe", Size: 5000},
					{Name: "SHA256SUMS.txt", Size: 128},
				},
			},
		},
	}

	got := GradeRepo(in)
	if got.Score >= 80 {
		t.Fatalf("expected heavy deductions for stale brands, got %d", got.Score)
	}
	var cats []string
	for _, f := range got.Findings {
		if strings.Contains(strings.ToLower(f.Message), "stale brand") {
			cats = append(cats, f.Category)
		}
	}
	if len(cats) != 3 {
		t.Fatalf("expected stale brand findings in all 3 categories (metadata, readme, releases), got %v", cats)
	}
}

func TestFindBrokenReadmeLinks(t *testing.T) {
	localDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(localDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDir, "docs", "valid.md"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}

	readme := `
[Valid](docs/valid.md#section)
[Missing Doc](docs/missing.md)
[Missing Spec](specifications/MISSING.pdf)
[Missing Changelog](CHANGELOG.md)
[External](https://github.com/urbanspress)
[Anchor](#top)
`
	broken := FindBrokenReadmeLinks(readme, nil, localDir)
	want := []string{"CHANGELOG.md", "docs/missing.md", "specifications/MISSING.pdf"}
	if len(broken) != len(want) {
		t.Fatalf("expected broken links %v, got %v", want, broken)
	}
	for i := range want {
		if broken[i] != want[i] {
			t.Fatalf("broken[%d] = %q, want %q", i, broken[i], want[i])
		}
	}
}

func TestGradeRepo_ReadmeVersionMismatchAndReleaseAssets(t *testing.T) {
	in := RepoAuditInput{
		Repo: RepoInfo{
			Name:        "studio.stable",
			Description: "Stable release channel",
			Topics:      []string{"studio"},
		},
		AllRepoSet: map[string]bool{
			"studio.stable":   true,
			"studio.progress": true,
		},
		HasReadme: true,
		Readme:    "# Studio\nVersion: v1.2.0\n## Features\n- Fast\n- Clean\n",
		Releases: []ReleaseInfo{
			{
				TagName: "v1.4.0",
				Name:    "Latest Build",
				Body:    "just some plain text without structure",
				Assets: []AssetInfo{
					{Name: "empty.zip", Size: 0},
				},
			},
			{
				TagName: "v1.3.0",
				Name:    "v1.3.0",
				Body:    "## Changes\n- Fixed bug",
				Assets: []AssetInfo{
					{Name: "studio.zip", Size: 2048},
				},
			},
		},
	}

	got := GradeRepo(in)
	if got.Score >= 75 {
		t.Fatalf("expected deductions for version mismatch, release title/notes/assets/checksums, got %d", got.Score)
	}
	joined := FormatTable(&AuditReport{Org: "urbanspress", RepoCount: 1, PortfolioScore: got.Score, Repos: []RepoScore{got}})
	for _, needle := range []string{"does not match latest published release", "missing clean semantic title", "missing structured release notes", "zero or empty attached assets", "SHA256SUMS.txt"} {
		if !strings.Contains(joined, needle) {
			t.Fatalf("expected output to contain %q, got:\n%s", needle, joined)
		}
	}
}

func TestValidateReadOnlyArgs(t *testing.T) {
	allowed := [][]string{
		{"repo", "list", "urbanspress", "--limit", "100"},
		{"release", "list", "--repo", "urbanspress/grab.progress"},
		{"api", "repos/urbanspress/grab.progress/releases"},
		{"api", "-X", "GET", "repos/urbanspress/grab.progress/readme"},
	}
	for _, args := range allowed {
		if err := validateReadOnlyArgs(args); err != nil {
			t.Fatalf("expected allowed %v, got %v", args, err)
		}
	}

	blocked := [][]string{
		{"repo", "delete", "urbanspress/foo"},
		{"release", "create", "v1.0.0"},
		{"api", "-X", "POST", "repos/urbanspress/grab.progress/releases"},
		{"api", "--method=DELETE", "repos/urbanspress/grab.progress"},
		{"api", "-f", "name=bad", "repos/urbanspress/grab.progress"},
	}
	for _, args := range blocked {
		if err := validateReadOnlyArgs(args); err == nil {
			t.Fatalf("expected blocked %v to return error", args)
		}
	}
}

func TestRun_EndToEndWithMockRunner(t *testing.T) {
	readmeB64 := base64.StdEncoding.EncodeToString([]byte("# Demo v2.0.0\n## Features\n- Fast\n- Safe\n[Guide](docs/guide.md)\n"))
	treeJSON, _ := json.Marshal(map[string]any{
		"tree": []map[string]string{
			{"path": "README.md", "type": "blob"},
			{"path": "docs/guide.md", "type": "blob"},
		},
	})
	releasesJSON, _ := json.Marshal([]ReleaseInfo{
		{
			TagName: "v2.0.0",
			Name:    "v2.0.0 — General Availability",
			Body:    "## What's New\n- Everything",
			Assets: []AssetInfo{
				{Name: "demo-linux-amd64.tar.gz", Size: 4096},
				{Name: "SHA256SUMS.txt", Size: 128},
			},
		},
	})
	reposJSON := `[{"name":"demo.progress","description":"Demo progress repo","repositoryTopics":[{"name":"go"}],"url":"https://github.com/urbanspress/demo.progress","isArchived":false,"isFork":false,"defaultBranchRef":{"name":"main"}}]`

	runner := &mockRunner{
		responses: map[string]string{
			"repo list urbanspress --limit 100 --json name,description,repositoryTopics,url,isArchived,isFork,defaultBranchRef": reposJSON,
			"api repos/urbanspress/demo.progress/readme":                      fmt.Sprintf(`{"content":%q,"encoding":"base64"}`, readmeB64),
			"api repos/urbanspress/demo.progress/git/trees/main?recursive=1":  string(treeJSON),
			"api repos/urbanspress/demo.progress/releases?per_page=30":        string(releasesJSON),
		},
	}

	report, err := Run(context.Background(), Options{Org: "urbanspress", Runner: runner})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if report.RepoCount != 1 || report.Repos[0].Score != 95 {
		// 100 - 5 (missing demo.stable pair) = 95
		t.Fatalf("expected 1 repo with score 95, got count=%d score=%d findings=%+v", report.RepoCount, report.Repos[0].Score, report.Repos[0].Findings)
	}
	md := FormatMarkdown(report)
	if !strings.Contains(md, "# GitHub Cosmetic Polish Audit (@urbanspress)") || !strings.Contains(md, "demo.progress: 95/100") {
		t.Fatalf("unexpected markdown output:\n%s", md)
	}
}

func TestGradeRepo_LocalBadgeVerificationAndPolish(t *testing.T) {
	staleSVG := `<svg><title>Release: v1.5.0</title><text>Groxy Desk</text><text>v1.5.0</text></svg>`
	validSVG := `<svg><title>Release: v1.6.9</title><text>RELEASE</text><text>v1.6.9</text></svg>`

	badIn := RepoAuditInput{
		Repo: RepoInfo{
			Name:        "datagrab.progress",
			Description: "Native desktop IDE",
			Topics:      []string{"grab", "ide"},
		},
		AllRepoSet: map[string]bool{"datagrab.progress": true, "datagrab.stable": true},
		HasReadme:  true,
		Readme:     "# DataGrab\n![Release v1.6.9](docs/badges/release-v1.5.0.svg)\n## Features\n- Fast\n```powershell\ngrab check\n```\n",
		TreePaths: map[string]bool{
			"README.md":                     true,
			"docs/badges/release-v1.5.0.svg": true,
		},
		BadgeContents: map[string]string{
			"docs/badges/release-v1.5.0.svg": staleSVG,
		},
		Releases: []ReleaseInfo{
			{
				TagName: "v1.6.9",
				Name:    "v1.6.9 — DataGrab",
				Body:    "## Highlights\n- Updated",
				Assets: []AssetInfo{
					{Name: "datagrab.exe", Size: 1024},
					{Name: "SHA256SUMS.txt", Size: 64},
				},
			},
		},
	}

	bad := GradeRepo(badIn)
	if bad.Score >= 85 {
		t.Fatalf("expected deductions for stale brand and version mismatch in local badge, got %d (findings: %+v)", bad.Score, bad.Findings)
	}
	if bad.PolishScore != 6 {
		t.Fatalf("expected PolishScore 6 (headings+code, badge failed), got %d", bad.PolishScore)
	}

	goodIn := badIn
	goodIn.Readme = "# DataGrab\n![Release v1.6.9](docs/badges/release-v1.6.9.svg)\n## Features\n- Fast\n```powershell\ngrab check\n```\n"
	goodIn.TreePaths = map[string]bool{
		"README.md":                     true,
		"docs/badges/release-v1.6.9.svg": true,
	}
	goodIn.BadgeContents = map[string]string{
		"docs/badges/release-v1.6.9.svg": validSVG,
	}

	good := GradeRepo(goodIn)
	if good.Score != 100 || good.PolishScore != 10 {
		t.Fatalf("expected 100/100 and PolishScore 10, got score=%d polish=%d findings=%+v", good.Score, good.PolishScore, good.Findings)
	}
}
