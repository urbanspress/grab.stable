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

func TestCheckWSLUbuntuParity(t *testing.T) {
	trueVal := true
	falseVal := false

	tests := []struct {
		name         string
		opts         Options
		wantStatus   Status
		wantContains []string
	}{
		{
			name: "all WSL tools and GOOS=linux ready",
			opts: Options{
				hostGOOS:    "windows",
				goInstalled: &trueVal,
				wslProbeFunc: func(ctx context.Context) ([]byte, error) {
					return []byte("FOUND:go\nFOUND:python3\nFOUND:node\nFOUND:grab\n"), nil
				},
			},
			wantStatus:   StatusPass,
			wantContains: []string{"GOOS=linux cross-compile ready", "go, python3, node, grab"},
		},
		{
			name: "missing grab in WSL reports missing tool and remediation",
			opts: Options{
				hostGOOS:    "windows",
				goInstalled: &trueVal,
				wslProbeFunc: func(ctx context.Context) ([]byte, error) {
					return []byte("FOUND:go\nFOUND:python3\nFOUND:node\nMISSING:grab\n"), nil
				},
			},
			wantStatus:   StatusPass,
			wantContains: []string{"Missing in WSL: grab", "go install ./cmd/grab"},
		},
		{
			name: "WSL unavailable reports remediation without failing strict mode",
			opts: Options{
				hostGOOS:    "windows",
				goInstalled: &falseVal,
				wslProbeFunc: func(ctx context.Context) ([]byte, error) {
					return nil, errors.New("exit status 1")
				},
			},
			wantStatus:   StatusPass,
			wantContains: []string{"WSL Ubuntu-24.04 is unavailable", "GOOS=linux cross-compile is missing", "wsl --install -d Ubuntu-24.04"},
		},
		{
			name: "native linux host skips WSL bridge probe",
			opts: Options{
				hostGOOS:    "linux",
				goInstalled: &trueVal,
			},
			wantStatus:   StatusPass,
			wantContains: []string{"Running natively on linux/", "WSL Ubuntu-24.04 bridge check skipped"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			item := CheckWSLUbuntuParity(tc.opts)
			if item.ID != "runtime.wsl_ubuntu" {
				t.Fatalf("expected ID runtime.wsl_ubuntu, got %q", item.ID)
			}
			if item.Status != tc.wantStatus {
				t.Fatalf("expected status %q, got %q", tc.wantStatus, item.Status)
			}
			combined := item.PlainEnglish + "\n" + item.Remediation
			for _, needle := range tc.wantContains {
				if !strings.Contains(combined, needle) {
					t.Fatalf("expected output %q to contain %q", combined, needle)
				}
			}
		})
	}
}
