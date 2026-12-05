// What this file does: Verifies that scaffolded AGENTS.md templates include the permanent GitHub Metadata & Release Parity Rule.
// What happens if deleted: Template regressions dropping release parity instructions from generated workspaces would go undetected.
package scaffolder

import (
	"strings"
	"testing"
)

func TestRenderAgentsMD_IncludesGitHubMetadataAndReleaseParityRule(t *testing.T) {
	rendered := string(renderAgentsMD())
	required := []string{
		"Permanent VIBE-RUN-SUMMARY-XXX.pdf Standard",
		"Technical Changes & Verification Gates",
		"What This Means for Users & Everyday Examples",
		"What Changed:",
		"Real-World User Example:",
		"Ecosystem Layer Impact & Upgrade Guide",
		"[COMPATIBLE]",
		"[SLIGHTLY COMPATIBLE]",
		"[UPGRADE REQUIRED]",
		"GrabLab CMS",
		"GrexBuilder",
		"Grex AI",
		"DataGrab",
		"GitHub Metadata & Release Parity Rule",
		"gh repo rename",
		"gh repo edit",
		"gh release edit",
		"SHA256SUMS.txt",
		"dist/v<version>*",
		"dist/verify-*",
		"gh release create v<version>",
		"Cross-OS Windows + Ubuntu 24.04 WSL Verification Gate",
		"CGO_ENABLED=0 go test -count=1 ./...",
		"node --test",
		"python tests/integration_e2e.py",
		"CGO_ENABLED=0 GOOS=linux go build ./...",
		"wsl -d Ubuntu-24.04 -- bash -lc",
	}
	for _, needle := range required {
		if !strings.Contains(rendered, needle) {
			t.Fatalf("expected renderAgentsMD() output to contain %q, got:\n%s", needle, rendered)
		}
	}
}
