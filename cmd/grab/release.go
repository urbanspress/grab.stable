// What this file does: Provides the `grab release` CLI helper to verify `dist/v<version>*` SHA256SUMS.txt (ignoring `dist/verify-*`) and `gh` scopes before release.
// What happens if deleted: The `grab release` CLI subcommand will no longer be available, though `grab doctor` and `AGENTS.md` rules remain intact.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"grab/internal/doctor"
)

type releaseCheckResult struct {
	Version     string            `json:"version"`
	DistDir     string            `json:"dist_dir"`
	ReleaseDir  string            `json:"release_dir"`
	Verified    int               `json:"verified_files"`
	IgnoredDirs []string          `json:"ignored_verify_dirs,omitempty"`
	GitHubAuth  doctor.CheckItem  `json:"github_auth"`
	NextSteps   []string          `json:"next_steps"`
}

func runRelease(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: grab release check [--dir <dist>] --version <X.Y.Z> [--json]")
		return 2
	}
	sub := args[0]
	if sub != "check" {
		fmt.Fprintf(stderr, "grab release: unknown subcommand %q (expected 'check')\n", sub)
		return 2
	}
	reordered := reorderFlags(args[1:], map[string]bool{"dir": true, "version": true})
	fs := flag.NewFlagSet("release check", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	distDir := fs.String("dir", "dist", "Distribution directory containing v<version>* folders")
	version := fs.String("version", "", "Release SemVer version (with or without leading v)")
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(reordered); err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 2)
	}
	ver := strings.TrimPrefix(strings.TrimSpace(*version), "v")
	if ver == "" {
		return writeCLIError(*asJSON, stdout, stderr, fmt.Errorf("--version is required (e.g. --version 1.6.9)"), 2)
	}

	res, err := checkReleaseDir(*distDir, ver, doctor.Options{})
	if err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 1)
	}
	if *asJSON {
		writeCLIJSON(stdout, res)
		if res.GitHubAuth.Status != doctor.StatusPass {
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "Release directory verified: %s (%d file(s) matched SHA256SUMS.txt)\n", res.ReleaseDir, res.Verified)
	if len(res.IgnoredDirs) > 0 {
		fmt.Fprintf(stdout, "Ignored scratch dir(s): %s\n", strings.Join(res.IgnoredDirs, ", "))
	}
	fmt.Fprintf(stdout, "GitHub CLI (%s): %s\n", strings.ToUpper(string(res.GitHubAuth.Status)), res.GitHubAuth.PlainEnglish)
	if res.GitHubAuth.Status != doctor.StatusPass && res.GitHubAuth.Remediation != "" {
		fmt.Fprintf(stdout, "  Fix: %s\n", res.GitHubAuth.Remediation)
	}
	fmt.Fprintln(stdout, "Parity steps (run after explicit approval):")
	for _, step := range res.NextSteps {
		fmt.Fprintf(stdout, "  %s\n", step)
	}
	if res.GitHubAuth.Status != doctor.StatusPass {
		return 1
	}
	return 0
}

func checkReleaseDir(distDir, version string, doctorOpts doctor.Options) (*releaseCheckResult, error) {
	absDist, err := filepath.Abs(distDir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(absDist)
	if err != nil {
		return nil, fmt.Errorf("read dist dir %s: %w", absDist, err)
	}

	var ignored []string
	var candidates []string
	prefix := "v" + version
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "verify-") {
			ignored = append(ignored, name)
			continue
		}
		if entry.IsDir() && (name == prefix || strings.HasPrefix(name, prefix+"-")) {
			candidates = append(candidates, filepath.Join(absDist, name))
		}
	}
	sort.Strings(ignored)
	sort.Strings(candidates)
	if len(candidates) == 0 {
		return nil, fmt.Errorf("no release directory matching %s* found in %s", prefix, absDist)
	}
	releaseDir := candidates[len(candidates)-1]

	sumsPath := filepath.Join(releaseDir, "SHA256SUMS.txt")
	rawSums, err := os.ReadFile(sumsPath)
	if err != nil {
		return nil, fmt.Errorf("missing SHA256SUMS.txt in %s: %w", releaseDir, err)
	}
	verifiedCount, err := verifySHA256Sums(releaseDir, string(rawSums))
	if err != nil {
		return nil, err
	}

	ghCheck := doctor.CheckGitHubCLIAuth(doctorOpts)
	tag := "v" + version
	return &releaseCheckResult{
		Version:     version,
		DistDir:     absDist,
		ReleaseDir:  releaseDir,
		Verified:    verifiedCount,
		IgnoredDirs: ignored,
		GitHubAuth:  ghCheck,
		NextSteps: []string{
			fmt.Sprintf(`git tag -a %s -m "Release %s"`, tag, tag),
			fmt.Sprintf(`git push origin main %s`, tag),
			fmt.Sprintf(`gh release create %s "%s/*" --title "%s"`, tag, filepath.ToSlash(releaseDir), tag),
		},
	}, nil
}

func verifySHA256Sums(releaseDir, content string) (int, error) {
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	count := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		parts := strings.Fields(trimmed)
		if len(parts) < 2 {
			return 0, fmt.Errorf("malformed SHA256SUMS.txt line: %q", line)
		}
		expectedHex := strings.ToLower(parts[0])
		relName := strings.TrimPrefix(parts[1], "*")
		targetPath := filepath.Join(releaseDir, filepath.FromSlash(relName))
		actualHex, err := sha256FileHex(targetPath)
		if err != nil {
			return 0, fmt.Errorf("hash %s: %w", relName, err)
		}
		if actualHex != expectedHex {
			return 0, fmt.Errorf("SHA256 mismatch for %s: expected %s, got %s", relName, expectedHex, actualHex)
		}
		count++
	}
	if count == 0 {
		return 0, fmt.Errorf("SHA256SUMS.txt in %s contains no entries", releaseDir)
	}
	return count, nil
}

func sha256FileHex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
