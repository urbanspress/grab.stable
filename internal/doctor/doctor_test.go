// What this file does: Tests `grab doctor` GitHub CLI (`gh`) authentication and token scope checks without leaking tokens.
// What happens if deleted: `grab doctor` loses automated regression coverage for `gh auth status` and `delete_repo` scope warnings.
package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestCheckGitHubCLIAuth(t *testing.T) {
	tests := []struct {
		name           string
		output         string
		err            error
		wantStatus     Status
		wantContains   string
		forbidContains string
	}{
		{
			name: "authenticated with all required scopes",
			output: `github.com
  ✓ Logged in to github.com account urbanspress (keyring)
  - Active account: true
  - Git operations protocol: https
  - Token: gho_SECRET_TOKEN_SHOULD_NEVER_APPEAR
  - Token scopes: 'delete_repo', 'gist', 'read:org', 'repo', 'workflow'
`,
			wantStatus:     StatusPass,
			wantContains:   "repo, workflow, delete_repo",
			forbidContains: "gho_SECRET_TOKEN_SHOULD_NEVER_APPEAR",
		},
		{
			name: "missing delete_repo scope emits actionable warning",
			output: `github.com
  ✓ Logged in to github.com account urbanspress (keyring)
  - Active account: true
  - Token: gho_ANOTHER_SECRET_TOKEN
  - Token scopes: 'gist', 'repo', 'workflow'
`,
			wantStatus:     StatusWarning,
			wantContains:   "gh auth refresh -h github.com -s delete_repo",
			forbidContains: "gho_ANOTHER_SECRET_TOKEN",
		},
		{
			name: "missing repo and workflow scopes",
			output: `github.com
  ✓ Logged in to github.com account urbanspress (keyring)
  - Token scopes: 'delete_repo'
`,
			wantStatus:   StatusWarning,
			wantContains: "repo, workflow",
		},
		{
			name:         "unauthenticated gh cli emits warning with fix command",
			output:       "You are not logged into any GitHub hosts. To log in, run: gh auth login\n",
			err:          errors.New("exit status 1"),
			wantStatus:   StatusWarning,
			wantContains: "gh auth refresh -h github.com -s delete_repo",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			item := CheckGitHubCLIAuth(Options{
				ghAuthStatusFunc: func(ctx context.Context) ([]byte, error) {
					return []byte(tc.output), tc.err
				},
			})
			if item.Status != tc.wantStatus {
				t.Fatalf("expected status %q, got %q (plain=%q remediation=%q)", tc.wantStatus, item.Status, item.PlainEnglish, item.Remediation)
			}
			combined := item.PlainEnglish + "\n" + item.Remediation
			if tc.wantContains != "" && !strings.Contains(combined, tc.wantContains) {
				t.Fatalf("expected output %q to contain %q", combined, tc.wantContains)
			}
			if tc.forbidContains != "" && strings.Contains(combined, tc.forbidContains) {
				t.Fatalf("secret token leaked in doctor check output: %q", combined)
			}
		})
	}
}
