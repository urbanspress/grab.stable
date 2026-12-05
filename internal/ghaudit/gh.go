// What this file does: Executes strict read-only `gh` CLI queries (`gh repo list`, `gh release list`, `gh api` GET) and parses GitHub metadata.
// What happens if deleted: `grab github audit` cannot fetch live repository, README, tree, or release data from GitHub.
package ghaudit

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

type execRunner struct {
	ghPath string
}

func newExecRunner() (*execRunner, error) {
	ghPath, err := exec.LookPath("gh")
	if err != nil {
		return nil, fmt.Errorf("GitHub CLI (gh) not found on PATH: %w", err)
	}
	return &execRunner{ghPath: ghPath}, nil
}

func (r *execRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	if err := validateReadOnlyArgs(args); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, r.ghPath, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return nil, fmt.Errorf("gh %s failed: %w", strings.Join(args, " "), err)
		}
		return nil, fmt.Errorf("gh %s failed: %s (%w)", strings.Join(args, " "), msg, err)
	}
	return out, nil
}

// validateReadOnlyArgs enforces Governance Rule 1: only read-only `gh` queries are permitted.
func validateReadOnlyArgs(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("refusing unsafe or incomplete gh command: %v", args)
	}
	switch {
	case args[0] == "repo" && args[1] == "list":
		return nil
	case args[0] == "release" && args[1] == "list":
		return nil
	case args[0] == "api":
		for i := 1; i < len(args); i++ {
			arg := args[i]
			lower := strings.ToLower(arg)
			switch {
			case arg == "-f" || arg == "-F" || arg == "--field" || arg == "--raw-field" || arg == "--input" ||
				strings.HasPrefix(arg, "--field=") || strings.HasPrefix(arg, "--raw-field=") || strings.HasPrefix(arg, "--input="):
				return fmt.Errorf("refusing mutating gh api flag %q in read-only audit", arg)
			case arg == "-X" || arg == "--method":
				if i+1 >= len(args) || !strings.EqualFold(args[i+1], "GET") {
					return fmt.Errorf("refusing non-GET gh api method in read-only audit")
				}
				i++
			case strings.HasPrefix(lower, "--method=") && !strings.EqualFold(strings.TrimPrefix(lower, "--method="), "get"):
				return fmt.Errorf("refusing non-GET gh api method %q in read-only audit", arg)
			case strings.HasPrefix(lower, "-x") && len(arg) > 2 && !strings.EqualFold(arg[2:], "get"):
				return fmt.Errorf("refusing non-GET gh api method %q in read-only audit", arg)
			}
		}
		return nil
	default:
		return fmt.Errorf("refusing non-read-only gh command: gh %s", strings.Join(args, " "))
	}
}

type ghRepoListItem struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	URL              string `json:"url"`
	IsArchived       bool   `json:"isArchived"`
	IsFork           bool   `json:"isFork"`
	RepositoryTopics []struct {
		Name string `json:"name"`
	} `json:"repositoryTopics"`
	DefaultBranchRef *struct {
		Name string `json:"name"`
	} `json:"defaultBranchRef"`
}

// FetchOrgRepos lists repositories in an organization using read-only `gh repo list`.
func FetchOrgRepos(ctx context.Context, runner CommandRunner, org string) ([]RepoInfo, error) {
	out, err := runner.Run(
		ctx,
		"repo", "list", org,
		"--limit", "100",
		"--json", "name,description,repositoryTopics,url,isArchived,isFork,defaultBranchRef",
	)
	if err != nil {
		return nil, err
	}
	var raw []ghRepoListItem
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parse gh repo list JSON: %w", err)
	}
	repos := make([]RepoInfo, 0, len(raw))
	for _, item := range raw {
		topics := make([]string, 0, len(item.RepositoryTopics))
		for _, t := range item.RepositoryTopics {
			if s := strings.TrimSpace(t.Name); s != "" {
				topics = append(topics, s)
			}
		}
		branch := "main"
		if item.DefaultBranchRef != nil && strings.TrimSpace(item.DefaultBranchRef.Name) != "" {
			branch = strings.TrimSpace(item.DefaultBranchRef.Name)
		}
		repos = append(repos, RepoInfo{
			Name:          item.Name,
			Description:   strings.TrimSpace(item.Description),
			Topics:        topics,
			URL:           item.URL,
			DefaultBranch: branch,
			IsArchived:    item.IsArchived,
			IsFork:        item.IsFork,
		})
	}
	return repos, nil
}

// FetchRepoReleases retrieves releases and assets via read-only `gh api` GET.
func FetchRepoReleases(ctx context.Context, runner CommandRunner, org, repo string) ([]ReleaseInfo, error) {
	endpoint := fmt.Sprintf("repos/%s/%s/releases?per_page=30", org, repo)
	out, err := runner.Run(ctx, "api", endpoint)
	if err != nil {
		return nil, err
	}
	var releases []ReleaseInfo
	if err := json.Unmarshal(out, &releases); err != nil {
		return nil, fmt.Errorf("parse releases JSON for %s/%s: %w", org, repo, err)
	}
	return releases, nil
}

type ghReadmeResponse struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

// FetchRepoReadme fetches README.md content via read-only `gh api` GET.
// Returns ("", false, nil) if the repository has no README (404).
func FetchRepoReadme(ctx context.Context, runner CommandRunner, org, repo string) (string, bool, error) {
	endpoint := fmt.Sprintf("repos/%s/%s/readme", org, repo)
	return fetchEncodedContent(ctx, runner, endpoint, fmt.Sprintf("%s/%s README.md", org, repo))
}

// FetchRepoFile fetches a repository file via read-only `gh api` GET.
// Returns ("", false, nil) if the file does not exist (404).
func FetchRepoFile(ctx context.Context, runner CommandRunner, org, repo, filePath string) (string, bool, error) {
	clean := strings.TrimPrefix(filepathSlash(strings.TrimSpace(filePath)), "./")
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" {
		return "", false, nil
	}
	endpoint := fmt.Sprintf("repos/%s/%s/contents/%s", org, repo, clean)
	return fetchEncodedContent(ctx, runner, endpoint, fmt.Sprintf("%s/%s %s", org, repo, clean))
}

func fetchEncodedContent(ctx context.Context, runner CommandRunner, endpoint, label string) (string, bool, error) {
	out, err := runner.Run(ctx, "api", endpoint)
	if err != nil {
		if isNotFoundError(err) {
			return "", false, nil
		}
		return "", false, err
	}
	var resp ghReadmeResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		return "", false, fmt.Errorf("parse content JSON for %s: %w", label, err)
	}
	if strings.EqualFold(resp.Encoding, "base64") {
		cleaned := strings.ReplaceAll(resp.Content, "\n", "")
		decoded, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			return "", false, fmt.Errorf("decode base64 for %s: %w", label, err)
		}
		return string(decoded), true, nil
	}
	if resp.Content == "" {
		return "", false, errors.New("empty file payload")
	}
	return resp.Content, true, nil
}

type ghTreeResponse struct {
	Tree []struct {
		Path string `json:"path"`
		Type string `json:"type"`
	} `json:"tree"`
}

// FetchRepoTree fetches the repository file tree via read-only `gh api` GET.
func FetchRepoTree(ctx context.Context, runner CommandRunner, org, repo, branch string) (map[string]bool, error) {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	endpoint := fmt.Sprintf("repos/%s/%s/git/trees/%s?recursive=1", org, repo, branch)
	out, err := runner.Run(ctx, "api", endpoint)
	if err != nil {
		if isNotFoundError(err) {
			return map[string]bool{}, nil
		}
		return nil, err
	}
	var resp ghTreeResponse
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, fmt.Errorf("parse tree JSON for %s/%s: %w", org, repo, err)
	}
	paths := make(map[string]bool, len(resp.Tree))
	for _, entry := range resp.Tree {
		p := strings.TrimPrefix(filepathSlash(entry.Path), "./")
		if p != "" {
			paths[p] = true
		}
	}
	return paths, nil
}

func filepathSlash(p string) string {
	return strings.ReplaceAll(p, "\\", "/")
}

func isNotFoundError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "404") || strings.Contains(msg, "not found")
}
