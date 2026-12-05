// What this file does: Defines data structures, options, and scorecard types for `grab github audit`.
// What happens if deleted: The `internal/ghaudit` package will fail to compile because all audit inputs and outputs depend on these types.
package ghaudit

import (
	"context"
	"time"
)

// CommandRunner abstracts `gh` CLI execution for deterministic unit testing.
type CommandRunner interface {
	Run(ctx context.Context, args ...string) ([]byte, error)
}

// Options configures a `grab github audit` run.
type Options struct {
	Org        string
	RepoFilter string
	Dir        string
	Runner     CommandRunner
}

// RepoInfo holds read-only GitHub repository metadata.
type RepoInfo struct {
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Topics        []string `json:"topics"`
	URL           string   `json:"url"`
	DefaultBranch string   `json:"default_branch"`
	IsArchived    bool     `json:"is_archived"`
	IsFork        bool     `json:"is_fork"`
}

// AssetInfo holds read-only GitHub release asset metadata.
type AssetInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// ReleaseInfo holds read-only GitHub release metadata.
type ReleaseInfo struct {
	TagName      string      `json:"tag_name"`
	Name         string      `json:"name"`
	Body         string      `json:"body"`
	IsDraft      bool        `json:"is_draft"`
	IsPrerelease bool        `json:"is_prerelease"`
	PublishedAt  string      `json:"published_at"`
	Assets       []AssetInfo `json:"assets"`
}

// Finding represents a single cosmetic polish deduction and its actionable fix.
type Finding struct {
	Category   string `json:"category"`
	Severity   string `json:"severity"`
	Deduction  int    `json:"deduction"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion"`
}

// RepoScore holds the 0-100 polish scorecard for one repository.
type RepoScore struct {
	Name         string    `json:"name"`
	Score        int       `json:"score"`
	PolishScore  int       `json:"polish_score"`
	Grade        string    `json:"grade"`
	ReleaseCount int       `json:"release_count"`
	LatestTag    string    `json:"latest_tag,omitempty"`
	PairStatus   string    `json:"pair_status"`
	Findings     []Finding `json:"findings,omitempty"`
	Error        string    `json:"error,omitempty"`
}

// AuditReport is the full portfolio scorecard produced by `grab github audit`.
type AuditReport struct {
	Org            string      `json:"org"`
	GeneratedAt    time.Time   `json:"generated_at"`
	PortfolioScore int         `json:"portfolio_score"`
	RepoCount      int         `json:"repo_count"`
	PerfectCount   int         `json:"perfect_count"`
	Repos          []RepoScore `json:"repos"`
}
