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
		"GitHub Metadata & Release Parity Rule",
		"gh repo rename",
		"gh repo edit",
		"gh release edit",
		"SHA256SUMS.txt",
		"dist/v<version>*",
		"dist/verify-*",
		"gh release create v<version>",
	}
	for _, needle := range required {
		if !strings.Contains(rendered, needle) {
			t.Fatalf("expected renderAgentsMD() output to contain %q, got:\n%s", needle, rendered)
		}
	}
}
