// What this file does: Implements the 0-100 cosmetic polish audit across GitHub metadata, README.md links/versions, and release assets, plus terminal/PDF formatting.
// What happens if deleted: `grab github audit` will have no grading engine, link checker, or scorecard formatter.
package ghaudit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	staleBrandTerms = []string{"groxy desk", "groxy ai", "grabman"}
	semverRe        = regexp.MustCompile(`v?\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?`)
	mdLinkRe        = regexp.MustCompile(`\[[^\]]*\]\(([^)]+)\)`)
	badgeSvgRe      = regexp.MustCompile(`docs/badges/[A-Za-z0-9_.-]+\.svg`)
	h2HeadingRe     = regexp.MustCompile(`(?m)^##\s+\S+`)
	versionBannerRe = regexp.MustCompile(`(?im)(?:^|\b)(?:version|latest\s+release|release|v)\s*[:=]?\s*(v?\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?)`)
)

// RepoAuditInput bundles all read-only inputs needed to grade one repository.
type RepoAuditInput struct {
	Repo          RepoInfo
	AllRepoSet    map[string]bool
	Readme        string
	HasReadme     bool
	TreePaths     map[string]bool
	BadgeContents map[string]string
	LocalDir      string
	Releases      []ReleaseInfo
	FetchErrors   []string
}

// Run executes the read-only @urbanspress GitHub portfolio audit.
func Run(ctx context.Context, opts Options) (*AuditReport, error) {
	org := strings.TrimSpace(opts.Org)
	if org == "" {
		org = "urbanspress"
	}
	runner := opts.Runner
	if runner == nil {
		r, err := newExecRunner()
		if err != nil {
			return nil, err
		}
		runner = r
	}

	repos, err := FetchOrgRepos(ctx, runner, org)
	if err != nil {
		return nil, err
	}

	allSet := make(map[string]bool, len(repos))
	for _, r := range repos {
		allSet[r.Name] = true
	}

	sort.Slice(repos, func(i, j int) bool {
		return strings.ToLower(repos[i].Name) < strings.ToLower(repos[j].Name)
	})

	filter := strings.TrimSpace(opts.RepoFilter)
	report := &AuditReport{
		Org:         org,
		GeneratedAt: time.Now().UTC(),
	}

	totalScore := 0
	for _, repo := range repos {
		if filter != "" && !strings.EqualFold(repo.Name, filter) {
			continue
		}
		input := RepoAuditInput{
			Repo:       repo,
			AllRepoSet: allSet,
			LocalDir:   resolveLocalRepoDir(opts.Dir, repo.Name),
		}

		if readme, ok, err := FetchRepoReadme(ctx, runner, org, repo.Name); err != nil {
			input.FetchErrors = append(input.FetchErrors, fmt.Sprintf("readme: %v", err))
		} else {
			input.Readme = readme
			input.HasReadme = ok
		}

		if tree, err := FetchRepoTree(ctx, runner, org, repo.Name, repo.DefaultBranch); err != nil {
			input.FetchErrors = append(input.FetchErrors, fmt.Sprintf("tree: %v", err))
		} else {
			input.TreePaths = tree
		}

		if releases, err := FetchRepoReleases(ctx, runner, org, repo.Name); err != nil {
			input.FetchErrors = append(input.FetchErrors, fmt.Sprintf("releases: %v", err))
		} else {
			input.Releases = releases
		}

		if input.HasReadme {
			input.BadgeContents = loadBadgeContents(ctx, runner, org, repo.Name, input)
		}

		score := GradeRepo(input)
		report.Repos = append(report.Repos, score)
		totalScore += score.Score
		if score.Score == 100 {
			report.PerfectCount++
		}
	}

	report.RepoCount = len(report.Repos)
	if report.RepoCount > 0 {
		report.PortfolioScore = totalScore / report.RepoCount
	}
	return report, nil
}

// GradeRepo scores a single repository from 0 to 100 across metadata, README, and releases.
func GradeRepo(in RepoAuditInput) RepoScore {
	res := RepoScore{
		Name:         in.Repo.Name,
		Score:        100,
		ReleaseCount: len(in.Releases),
		PairStatus:   checkPairStatus(in.Repo.Name, in.AllRepoSet),
	}
	if len(in.FetchErrors) > 0 {
		res.Error = strings.Join(in.FetchErrors, "; ")
	}

	var findings []Finding
	findings = append(findings, auditMetadata(in.Repo, res.PairStatus)...)

	latestTag := latestPublishedTag(in.Releases)
	res.LatestTag = latestTag
	findings = append(findings, auditReadme(in, latestTag)...)
	findings = append(findings, auditReleases(in.Repo.Name, in.Releases)...)

	polishScore, polishBonus := computeMarkdownBadgePolish(in, findings)
	res.PolishScore = polishScore

	for _, f := range findings {
		res.Score -= f.Deduction
	}
	res.Score += polishBonus
	if res.Score > 100 {
		res.Score = 100
	}
	if res.Score < 0 {
		res.Score = 0
	}
	res.Findings = findings
	res.Grade = scoreGrade(res.Score)
	return res
}

func auditMetadata(repo RepoInfo, pairStatus string) []Finding {
	var findings []Finding

	if strings.TrimSpace(repo.Description) == "" {
		findings = append(findings, Finding{
			Category:   "metadata",
			Severity:   "high",
			Deduction:  10,
			Message:    "Repository About description is empty",
			Suggestion: fmt.Sprintf("Add a concise About description via `gh repo edit %s --description \"...\"`.", repo.Name),
		})
	}

	if len(repo.Topics) == 0 {
		findings = append(findings, Finding{
			Category:   "metadata",
			Severity:   "medium",
			Deduction:  5,
			Message:    "Repository has no topic tags",
			Suggestion: fmt.Sprintf("Add topic tags via `gh repo edit %s --add-topic ...`.", repo.Name),
		})
	}

	if strings.HasPrefix(pairStatus, "missing ") {
		findings = append(findings, Finding{
			Category:   "metadata",
			Severity:   "medium",
			Deduction:  5,
			Message:    fmt.Sprintf("Naming parity gap: %s", pairStatus),
			Suggestion: "Ensure matching `.progress` and `.stable` repository pair exists under the organization.",
		})
	}

	if stale := findStaleBrands(repo.Name, repo.Description, strings.Join(repo.Topics, " ")); len(stale) > 0 {
		findings = append(findings, Finding{
			Category:   "metadata",
			Severity:   "high",
			Deduction:  10,
			Message:    fmt.Sprintf("Stale brand reference in repository metadata (%s)", strings.Join(stale, ", ")),
			Suggestion: "Remove legacy `Groxy Desk`, `Groxy AI`, and `grabman` references from repo name, About description, and topics.",
		})
	}

	return findings
}

func auditReadme(in RepoAuditInput, latestTag string) []Finding {
	if !in.HasReadme || strings.TrimSpace(in.Readme) == "" {
		return []Finding{{
			Category:   "readme",
			Severity:   "high",
			Deduction:  35,
			Message:    "README.md is missing or empty",
			Suggestion: "Add a root README.md documenting key features, latest release version, and valid relative doc links.",
		}}
	}

	var findings []Finding
	readme := in.Readme

	if !hasFeaturesSection(readme) {
		findings = append(findings, Finding{
			Category:   "readme",
			Severity:   "medium",
			Deduction:  10,
			Message:    "README.md does not clearly list key features",
			Suggestion: "Add a `## Features` section with bullet points summarizing key capabilities.",
		})
	}

	if mismatch := checkReadmeVersion(readme, latestTag); mismatch != "" {
		findings = append(findings, Finding{
			Category:   "readme",
			Severity:   "medium",
			Deduction:  10,
			Message:    mismatch,
			Suggestion: fmt.Sprintf("Update README.md version references/banners to match latest published release %s.", latestTag),
		})
	}

	broken := FindBrokenReadmeLinks(readme, in.TreePaths, in.LocalDir)
	if len(broken) > 0 {
		deduction := len(broken) * 5
		if deduction > 15 {
			deduction = 15
		}
		findings = append(findings, Finding{
			Category:   "readme",
			Severity:   "high",
			Deduction:  deduction,
			Message:    fmt.Sprintf("README.md has %d broken relative link(s): %s", len(broken), strings.Join(broken, ", ")),
			Suggestion: "Fix or remove broken relative markdown links (`docs/...`, `specifications/...`, `CHANGELOG.md`).",
		})
	}

	if stale := findStaleBrands(readme); len(stale) > 0 {
		findings = append(findings, Finding{
			Category:   "readme",
			Severity:   "high",
			Deduction:  10,
			Message:    fmt.Sprintf("Stale brand reference in README.md (%s)", strings.Join(stale, ", ")),
			Suggestion: "Replace legacy `Groxy Desk`, `Groxy AI`, and `grabman` mentions in README.md with current branding.",
		})
	}

	findings = append(findings, auditLocalBadges(in, latestTag)...)

	return findings
}

func auditReleases(repoName string, releases []ReleaseInfo) []Finding {
	var published []ReleaseInfo
	for _, r := range releases {
		if !r.IsDraft {
			published = append(published, r)
		}
	}
	if len(published) == 0 {
		return []Finding{{
			Category:   "releases",
			Severity:   "high",
			Deduction:  15,
			Message:    "No published GitHub releases found",
			Suggestion: fmt.Sprintf("Publish a semantic release for %s with structured notes, binaries/bundles, and SHA256SUMS.txt.", repoName),
		}}
	}

	var findings []Finding
	var badTitles, badNotes, missingAssets, missingChecksums, staleReleases []string

	for _, rel := range published {
		tag := rel.TagName
		if !isCleanSemanticTitle(rel.Name, tag) {
			badTitles = append(badTitles, tag)
		}
		if !hasStructuredNotes(rel.Body) {
			badNotes = append(badNotes, tag)
		}
		if !hasValidAssets(rel.Assets) {
			missingAssets = append(missingAssets, tag)
		} else if !hasChecksumAsset(rel.Assets) {
			missingChecksums = append(missingChecksums, tag)
		}
		if hasStaleReleaseBrand(rel) {
			staleReleases = append(staleReleases, tag)
		}
	}

	if len(badTitles) > 0 {
		ded := capInt(len(badTitles)*5, 10)
		findings = append(findings, Finding{
			Category:   "releases",
			Severity:   "medium",
			Deduction:  ded,
			Message:    fmt.Sprintf("Release(s) missing clean semantic title: %s", strings.Join(badTitles, ", ")),
			Suggestion: "Title each release with a clear SemVer tag and summary (e.g. `v1.6.9 — Release Title`).",
		})
	}
	if len(badNotes) > 0 {
		ded := capInt(len(badNotes)*5, 10)
		findings = append(findings, Finding{
			Category:   "releases",
			Severity:   "medium",
			Deduction:  ded,
			Message:    fmt.Sprintf("Release(s) missing structured release notes: %s", strings.Join(badNotes, ", ")),
			Suggestion: "Add structured markdown headings (`##`) or bulleted changelog notes to each release.",
		})
	}
	if len(missingAssets) > 0 {
		ded := capInt(len(missingAssets)*10, 20)
		findings = append(findings, Finding{
			Category:   "releases",
			Severity:   "high",
			Deduction:  ded,
			Message:    fmt.Sprintf("Release(s) have zero or empty attached assets: %s", strings.Join(missingAssets, ", ")),
			Suggestion: "Attach non-empty release artifacts (binaries, installers, bundles, PDFs, SHA256SUMS.txt) to each release.",
		})
	}
	if len(missingChecksums) > 0 {
		findings = append(findings, Finding{
			Category:   "releases",
			Severity:   "low",
			Deduction:  5,
			Message:    fmt.Sprintf("Release(s) missing SHA256SUMS.txt checksum manifest: %s", strings.Join(missingChecksums, ", ")),
			Suggestion: "Include `SHA256SUMS.txt` alongside release assets for integrity verification.",
		})
	}
	if len(staleReleases) > 0 {
		ded := capInt(len(staleReleases)*10, 15)
		findings = append(findings, Finding{
			Category:   "releases",
			Severity:   "high",
			Deduction:  ded,
			Message:    fmt.Sprintf("Release(s) contain stale brand leftovers (`Groxy Desk`/`Groxy AI`/`grabman`): %s", strings.Join(staleReleases, ", ")),
			Suggestion: "Clean legacy `Groxy Desk`, `Groxy AI`, and `grabman` text from release titles, notes, and asset names.",
		})
	}

	return findings
}

// FindBrokenReadmeLinks extracts relative markdown links from README.md and verifies
// each target against treePaths and/or localDir.
func FindBrokenReadmeLinks(readme string, treePaths map[string]bool, localDir string) []string {
	matches := mdLinkRe.FindAllStringSubmatch(readme, -1)
	if len(matches) == 0 {
		return nil
	}
	// If neither treePaths nor localDir is available, skip link existence checks rather than false-positiving.
	if len(treePaths) == 0 && localDir == "" {
		return nil
	}

	seen := make(map[string]bool)
	var broken []string
	for _, m := range matches {
		raw := strings.TrimSpace(m[1])
		if raw == "" {
			continue
		}
		// Strip optional markdown link title: path "title"
		if idx := strings.IndexAny(raw, " \t"); idx > 0 {
			raw = raw[:idx]
		}
		raw = strings.Trim(raw, "<>")
		lower := strings.ToLower(raw)
		if strings.HasPrefix(lower, "http://") ||
			strings.HasPrefix(lower, "https://") ||
			strings.HasPrefix(lower, "mailto:") ||
			strings.HasPrefix(lower, "tel:") ||
			strings.HasPrefix(lower, "data:") ||
			strings.HasPrefix(raw, "#") {
			continue
		}
		// Strip #anchor and ?query
		if idx := strings.IndexAny(raw, "#?"); idx >= 0 {
			raw = raw[:idx]
		}
		clean := strings.TrimPrefix(filepathSlash(raw), "./")
		clean = strings.TrimPrefix(clean, "/")
		clean = strings.TrimSuffix(clean, "/")
		if clean == "" || seen[clean] {
			continue
		}
		seen[clean] = true

		if !linkTargetExists(clean, treePaths, localDir) {
			broken = append(broken, clean)
		}
	}
	sort.Strings(broken)
	return broken
}

func linkTargetExists(target string, treePaths map[string]bool, localDir string) bool {
	if len(treePaths) > 0 {
		if treePaths[target] {
			return true
		}
		prefix := target + "/"
		for p := range treePaths {
			if strings.HasPrefix(p, prefix) {
				return true
			}
		}
	}
	if localDir != "" {
		full := filepath.Join(localDir, filepath.FromSlash(target))
		if _, err := os.Stat(full); err == nil {
			return true
		}
	}
	return false
}

func checkPairStatus(name string, allSet map[string]bool) string {
	switch {
	case strings.HasSuffix(name, ".progress"):
		counterpart := strings.TrimSuffix(name, ".progress") + ".stable"
		if allSet[counterpart] {
			return "paired"
		}
		return "missing " + counterpart
	case strings.HasSuffix(name, ".stable"):
		counterpart := strings.TrimSuffix(name, ".stable") + ".progress"
		if allSet[counterpart] {
			return "paired"
		}
		return "missing " + counterpart
	default:
		return "standalone"
	}
}

func latestPublishedTag(releases []ReleaseInfo) string {
	for _, r := range releases {
		if !r.IsDraft && strings.TrimSpace(r.TagName) != "" {
			return strings.TrimSpace(r.TagName)
		}
	}
	return ""
}

func hasFeaturesSection(readme string) bool {
	lower := strings.ToLower(readme)
	if strings.Contains(lower, "features") || strings.Contains(lower, "capabilities") || strings.Contains(lower, "highlights") {
		return true
	}
	// Fallback: at least 2 bullet items
	bullets := 0
	for _, line := range strings.Split(readme, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			bullets++
			if bullets >= 2 {
				return true
			}
		}
	}
	return false
}

func checkReadmeVersion(readme, latestTag string) string {
	if latestTag == "" {
		return ""
	}
	normLatest := normalizeSemver(latestTag)
	if normLatest == "" {
		return ""
	}
	matches := versionBannerRe.FindAllStringSubmatch(readme, -1)
	if len(matches) == 0 {
		return ""
	}
	hasLatest := false
	var mismatched []string
	seen := make(map[string]bool)
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		norm := normalizeSemver(m[1])
		if norm == "" {
			continue
		}
		if norm == normLatest {
			hasLatest = true
		} else if !seen[m[1]] {
			seen[m[1]] = true
			mismatched = append(mismatched, m[1])
		}
	}
	if !hasLatest && len(mismatched) > 0 {
		return fmt.Sprintf("README.md version banner (%s) does not match latest published release (%s)", strings.Join(mismatched, ", "), latestTag)
	}
	return ""
}

func extractBadgePaths(readme string) []string {
	matches := badgeSvgRe.FindAllString(readme, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	var out []string
	for _, m := range matches {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

func loadBadgeContents(ctx context.Context, runner CommandRunner, org, repo string, in RepoAuditInput) map[string]string {
	badges := extractBadgePaths(in.Readme)
	if len(badges) == 0 {
		return nil
	}
	contents := make(map[string]string, len(badges))
	for _, p := range badges {
		if in.LocalDir != "" {
			if data, err := os.ReadFile(filepath.Join(in.LocalDir, filepath.FromSlash(p))); err == nil {
				contents[p] = string(data)
				continue
			}
		}
		if len(in.TreePaths) > 0 && !in.TreePaths[p] {
			continue
		}
		if content, ok, err := FetchRepoFile(ctx, runner, org, repo, p); err == nil && ok {
			contents[p] = content
		}
	}
	return contents
}

func readBadgeContent(in RepoAuditInput, badgePath string) string {
	if in.BadgeContents != nil {
		if content, ok := in.BadgeContents[badgePath]; ok {
			return content
		}
	}
	if in.LocalDir != "" {
		if data, err := os.ReadFile(filepath.Join(in.LocalDir, filepath.FromSlash(badgePath))); err == nil {
			return string(data)
		}
	}
	return ""
}

func isReleaseBadge(badgePath, svgContent string) bool {
	base := strings.ToLower(filepath.Base(badgePath))
	if strings.HasPrefix(base, "release-") {
		return true
	}
	lowerSVG := strings.ToLower(svgContent)
	return strings.Contains(lowerSVG, "<title>release") || strings.Contains(lowerSVG, ">release<")
}

func auditLocalBadges(in RepoAuditInput, latestTag string) []Finding {
	badges := extractBadgePaths(in.Readme)
	if len(badges) == 0 {
		return nil
	}
	normLatest := normalizeSemver(latestTag)
	var findings []Finding

	for _, p := range badges {
		svgContent := readBadgeContent(in, p)
		if svgContent != "" {
			if stale := findStaleBrands(svgContent); len(stale) > 0 {
				findings = append(findings, Finding{
					Category:   "readme",
					Severity:   "high",
					Deduction:  10,
					Message:    fmt.Sprintf("Stale brand reference in local badge %s (%s)", p, strings.Join(stale, ", ")),
					Suggestion: fmt.Sprintf("Update %s to remove legacy `Groxy Desk`, `Groxy AI`, and `grabman` text.", p),
				})
			}
		}

		if normLatest == "" || !isReleaseBadge(p, svgContent) {
			continue
		}

		var foundMismatches []string
		matchedContent := false
		if svgContent != "" {
			svgVersions := semverRe.FindAllString(svgContent, -1)
			for _, v := range svgVersions {
				if normalizeSemver(v) == normLatest {
					matchedContent = true
				} else {
					foundMismatches = append(foundMismatches, v)
				}
			}
			if len(svgVersions) > 0 && !matchedContent {
				findings = append(findings, Finding{
					Category:   "readme",
					Severity:   "medium",
					Deduction:  10,
					Message:    fmt.Sprintf("Local badge %s content version (%s) does not match latest published release (%s)", p, strings.Join(foundMismatches, ", "), latestTag),
					Suggestion: fmt.Sprintf("Create docs/badges/release-%s.svg and update README.md to reference it.", latestTag),
				})
				continue
			}
		}

		if fileSemver := semverRe.FindString(filepath.Base(p)); fileSemver != "" && normalizeSemver(fileSemver) != normLatest {
			findings = append(findings, Finding{
				Category:   "readme",
				Severity:   "medium",
				Deduction:  10,
				Message:    fmt.Sprintf("Local badge %s filename version (%s) does not match latest published release (%s)", p, fileSemver, latestTag),
				Suggestion: fmt.Sprintf("Create docs/badges/release-%s.svg and update README.md to reference it.", latestTag),
			})
		}
	}
	return findings
}

func computeMarkdownBadgePolish(in RepoAuditInput, findings []Finding) (int, int) {
	if !in.HasReadme || strings.TrimSpace(in.Readme) == "" {
		return 0, 0
	}
	polish := 0
	if h2HeadingRe.MatchString(in.Readme) {
		polish += 3
	}
	if strings.Contains(in.Readme, "```") {
		polish += 3
	}
	badges := extractBadgePaths(in.Readme)
	if len(badges) > 0 && !hasBadgeError(findings) {
		polish += 4
	}
	bonus := 0
	if polish == 10 {
		bonus = 5
	}
	return polish, bonus
}

func hasBadgeError(findings []Finding) bool {
	for _, f := range findings {
		msg := strings.ToLower(f.Message)
		if strings.Contains(msg, "local badge") || (strings.Contains(msg, "broken relative link") && strings.Contains(msg, "docs/badges/")) {
			return true
		}
	}
	return false
}

func normalizeSemver(s string) string {
	m := semverRe.FindString(strings.TrimSpace(s))
	return strings.TrimPrefix(m, "v")
}

func isCleanSemanticTitle(title, tag string) bool {
	t := strings.TrimSpace(title)
	if t == "" {
		return false
	}
	return semverRe.MatchString(t) || (tag != "" && strings.Contains(t, tag))
}

func hasStructuredNotes(body string) bool {
	b := strings.TrimSpace(body)
	if b == "" {
		return false
	}
	for _, line := range strings.Split(b, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") {
			return true
		}
	}
	return false
}

func hasValidAssets(assets []AssetInfo) bool {
	if len(assets) == 0 {
		return false
	}
	for _, a := range assets {
		if a.Size <= 0 {
			return false
		}
	}
	return true
}

func hasChecksumAsset(assets []AssetInfo) bool {
	for _, a := range assets {
		upper := strings.ToUpper(a.Name)
		if upper == "SHA256SUMS.TXT" || strings.HasSuffix(upper, ".SHA256") || strings.Contains(upper, "CHECKSUM") {
			return true
		}
	}
	return false
}

func hasStaleReleaseBrand(rel ReleaseInfo) bool {
	if len(findStaleBrands(rel.Name, rel.Body)) > 0 {
		return true
	}
	for _, a := range rel.Assets {
		if len(findStaleBrands(a.Name)) > 0 {
			return true
		}
	}
	return false
}

func findStaleBrands(texts ...string) []string {
	joined := strings.ToLower(strings.Join(texts, "\n"))
	var found []string
	for _, term := range staleBrandTerms {
		if strings.Contains(joined, term) {
			found = append(found, term)
		}
	}
	return found
}

func resolveLocalRepoDir(baseDir, repoName string) string {
	if strings.TrimSpace(baseDir) == "" {
		return ""
	}
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return ""
	}
	if strings.EqualFold(filepath.Base(abs), repoName) {
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			return abs
		}
	}
	sibling := filepath.Join(filepath.Dir(abs), repoName)
	if info, err := os.Stat(sibling); err == nil && info.IsDir() {
		return sibling
	}
	return ""
}

func scoreGrade(score int) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 60:
		return "D"
	default:
		return "F"
	}
}

func capInt(val, max int) int {
	if val > max {
		return max
	}
	return val
}

// FormatTable renders a clean terminal scorecard table and actionable fix list.
func FormatTable(report *AuditReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "GitHub Cosmetic Polish Scorecard (@%s)\n", report.Org)
	fmt.Fprintf(&b, "Portfolio Score: %d/100 (%d/%d repos at 100/100)\n\n", report.PortfolioScore, report.PerfectCount, report.RepoCount)

	if report.RepoCount == 0 {
		b.WriteString("No repositories found.\n")
		return b.String()
	}

	fmt.Fprintf(&b, "%-28s  %-5s  %-6s  %-5s  %-10s  %-10s  %s\n", "REPOSITORY", "SCORE", "POLISH", "GRADE", "RELEASES", "LATEST", "PAIRING")
	fmt.Fprintf(&b, "%-28s  %-5s  %-6s  %-5s  %-10s  %-10s  %s\n", strings.Repeat("-", 28), "-----", "------", "-----", "----------", "----------", "----------")
	for _, r := range report.Repos {
		latest := r.LatestTag
		if latest == "" {
			latest = "-"
		}
		fmt.Fprintf(&b, "%-28s  %3d   %2d/10   %-5s  %-10d  %-10s  %s\n", r.Name, r.Score, r.PolishScore, r.Grade, r.ReleaseCount, latest, r.PairStatus)
	}

	hasFixes := false
	for _, r := range report.Repos {
		if len(r.Findings) == 0 && r.Error == "" {
			continue
		}
		if !hasFixes {
			b.WriteString("\nActionable Fixes:\n")
			hasFixes = true
		}
		fmt.Fprintf(&b, "\n[%s] (%d/100)\n", r.Name, r.Score)
		if r.Error != "" {
			fmt.Fprintf(&b, "  - [WARN] Fetch warning: %s\n", r.Error)
		}
		for _, f := range r.Findings {
			fmt.Fprintf(&b, "  - [-%d %s/%s] %s\n", f.Deduction, f.Category, f.Severity, f.Message)
			fmt.Fprintf(&b, "    Fix: %s\n", f.Suggestion)
		}
	}
	return b.String()
}

// FormatMarkdown renders the scorecard in Markdown for `internal/runreport` PDF generation.
func FormatMarkdown(report *AuditReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# GitHub Cosmetic Polish Audit (@%s)\n\n", report.Org)
	fmt.Fprintf(&b, "Generated: %s\n", report.GeneratedAt.Format(time.RFC3339))
	fmt.Fprintf(&b, "Portfolio Score: %d / 100 (%d of %d repositories scored 100/100)\n\n", report.PortfolioScore, report.PerfectCount, report.RepoCount)

	b.WriteString("## Repository Scorecard\n\n")
	for _, r := range report.Repos {
		latest := r.LatestTag
		if latest == "" {
			latest = "none"
		}
		fmt.Fprintf(&b, "- %s: %d/100 (Grade %s) | Polish: %d/10 | Releases: %d | Latest: %s | Pair: %s\n",
			r.Name, r.Score, r.Grade, r.PolishScore, r.ReleaseCount, latest, r.PairStatus)
	}

	b.WriteString("\n## Actionable Fix List\n\n")
	anyFix := false
	for _, r := range report.Repos {
		if len(r.Findings) == 0 && r.Error == "" {
			continue
		}
		anyFix = true
		fmt.Fprintf(&b, "%s (%d/100):\n", r.Name, r.Score)
		if r.Error != "" {
			fmt.Fprintf(&b, "  Fetch warning: %s\n", r.Error)
		}
		for _, f := range r.Findings {
			fmt.Fprintf(&b, "  [-%d %s/%s] %s -> Fix: %s\n", f.Deduction, f.Category, f.Severity, f.Message, f.Suggestion)
		}
		b.WriteString("\n")
	}
	if !anyFix {
		b.WriteString("All audited repositories achieved 100/100 with zero cosmetic polish deductions.\n")
	}
	return b.String()
}
