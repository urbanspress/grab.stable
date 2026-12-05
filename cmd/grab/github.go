// What this file does: Provides the `grab github audit` CLI subcommand to run read-only GitHub cosmetic polish audits and optional PDF exports.
// What happens if deleted: The `grab github` CLI subcommand will no longer be available, though `internal/ghaudit` remains intact.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"grab/internal/ghaudit"
	"grab/internal/runreport"
)

func runGitHub(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return runGitHubWithRunner(ctx, args, stdout, stderr, nil)
}

func runGitHubWithRunner(ctx context.Context, args []string, stdout, stderr io.Writer, runner ghaudit.CommandRunner) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "usage: grab github audit [--org <org>] [--repo <name>] [--dir <path>] [--pdf] [--json]")
		return 2
	}
	if args[0] != "audit" {
		fmt.Fprintf(stderr, "grab github: unknown subcommand %q (expected 'audit')\n", args[0])
		return 2
	}

	reordered := reorderFlags(args[1:], map[string]bool{"org": true, "repo": true, "dir": true})
	fs := flag.NewFlagSet("github audit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	org := fs.String("org", "urbanspress", "GitHub organization to audit read-only")
	repo := fs.String("repo", "", "Optional single repository name filter")
	dir := fs.String("dir", ".", "Workspace directory for local link checks and specifications/GITHUB-COSMETIC-AUDIT.pdf")
	asPDF := fs.Bool("pdf", false, "Write specifications/GITHUB-COSMETIC-AUDIT.pdf via internal/runreport")
	asJSON := fs.Bool("json", false, "Output JSON scorecard")
	if err := fs.Parse(reordered); err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 2)
	}

	report, err := ghaudit.Run(ctx, ghaudit.Options{
		Org:        strings.TrimSpace(*org),
		RepoFilter: strings.TrimSpace(*repo),
		Dir:        strings.TrimSpace(*dir),
		Runner:     runner,
	})
	if err != nil {
		return writeCLIError(*asJSON, stdout, stderr, err, 1)
	}

	var pdfPath string
	if *asPDF {
		md := ghaudit.FormatMarkdown(report)
		pdfPath, err = runreport.GenerateNamed(*dir, "GITHUB-COSMETIC-AUDIT.pdf", strings.NewReader(md))
		if err != nil {
			return writeCLIError(*asJSON, stdout, stderr, err, 1)
		}
	}

	if *asJSON {
		if pdfPath != "" {
			writeCLIJSON(stdout, struct {
				*ghaudit.AuditReport
				PDFPath string `json:"pdf_path"`
			}{
				AuditReport: report,
				PDFPath:     pdfPath,
			})
		} else {
			writeCLIJSON(stdout, report)
		}
		return 0
	}

	fmt.Fprint(stdout, ghaudit.FormatTable(report))
	if pdfPath != "" {
		fmt.Fprintf(stdout, "\nPDF report written: %s\n", pdfPath)
	}
	return 0
}
