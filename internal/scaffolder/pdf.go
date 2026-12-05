package scaffolder

import (
	"strings"

	"grab/internal/runreport"
)

// GenerateVibeRunSummaryPDF renders a numbered specifications/VIBE-RUN-SUMMARY-NNN.pdf
// inside dir using the native internal/runreport PDF engine.
func GenerateVibeRunSummaryPDF(dir, markdownBody string) (string, error) {
	return runreport.Generate(dir, strings.NewReader(markdownBody))
}
