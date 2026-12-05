// What this file does: Turns structured or markdown run summaries into numbered VIBE-RUN-SUMMARY-NNN.pdf documents and enforces the permanent user-impact and ecosystem-upgrade standard.
// What happens if deleted: The grab report pdf command and automated VIBE-RUN-SUMMARY-NNN.pdf generation stop working.
package runreport

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"codeberg.org/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

const (
	// StatusCompatible marks a neighboring layer that works with zero changes required (green badge).
	StatusCompatible = "COMPATIBLE"
	// StatusSlightlyCompatible marks a layer that works in backwards-compatible mode but benefits from a minor upgrade (amber badge).
	StatusSlightlyCompatible = "SLIGHTLY COMPATIBLE"
	// StatusUpgradeRecommended is an alias for StatusSlightlyCompatible (amber badge).
	StatusUpgradeRecommended = "UPGRADE RECOMMENDED"
	// StatusUpgradeRequired marks a neighboring layer that must be upgraded for compatibility (red badge).
	StatusUpgradeRequired = "UPGRADE REQUIRED"
)

// EcosystemLayerImpact describes how a neighboring Urbanspress ecosystem layer interacts with the milestone changes.
type EcosystemLayerImpact struct {
	Layer           string
	Status          string
	Impact          string
	UpgradeRequired bool
	VersionNote     string
}

// RunSummarySpec represents the permanent three-part VIBE-RUN-SUMMARY-XXX.pdf specification.
type RunSummarySpec struct {
	Title                string
	TechnicalChanges     []string
	VerificationGates    []string
	PlainEnglishHeadline string
	WhatChanged          []string
	RealWorldUserExample string
	EcosystemImpactIntro string
	EcosystemLayers      []EcosystemLayerImpact
	RemainingWork        []string
}

func Command(args []string, input io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("grab report pdf", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", ".", "project directory")
	strict := flags.Bool("strict-standard", false, "require mandatory Technical Changes, What This Means for Users & Everyday Examples, and Ecosystem Layer Impact sections")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	if *strict {
		body, err := readReportBody(input)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if err := ValidateStandardSections(body); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		input = strings.NewReader(body)
	}
	file, err := Generate(*dir, input)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(stdout, file)
	return 0
}

// BuildSummaryMarkdown validates and formats a RunSummarySpec into canonical Markdown adhering to the permanent VIBE-RUN-SUMMARY-XXX.pdf standard.
func BuildSummaryMarkdown(spec RunSummarySpec) (string, error) {
	title := strings.TrimSpace(spec.Title)
	if title == "" {
		return "", errors.New("run summary title is required")
	}
	if len(spec.TechnicalChanges) == 0 {
		return "", errors.New("run summary requires at least one technical change entry")
	}
	if len(spec.VerificationGates) == 0 {
		return "", errors.New("run summary requires at least one verification gate entry")
	}
	headline := strings.TrimSpace(spec.PlainEnglishHeadline)
	if headline == "" {
		return "", errors.New("run summary requires a plain-English headline")
	}
	if len(spec.WhatChanged) == 0 {
		return "", errors.New("run summary requires at least one What Changed entry")
	}
	example := strings.TrimSpace(spec.RealWorldUserExample)
	if example == "" {
		return "", errors.New("run summary requires a Real-World User Example")
	}
	if len(spec.EcosystemLayers) == 0 {
		return "", errors.New("run summary requires Ecosystem Layer Impact & Upgrade Guide entries")
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)

	b.WriteString("## Technical Changes & Verification Gates\n\n")
	b.WriteString("### Technical Changes\n")
	for _, item := range spec.TechnicalChanges {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			fmt.Fprintf(&b, "- %s\n", trimmed)
		}
	}
	b.WriteString("\n### Verification Gates\n")
	for _, gate := range spec.VerificationGates {
		if trimmed := strings.TrimSpace(gate); trimmed != "" {
			fmt.Fprintf(&b, "- %s\n", trimmed)
		}
	}

	b.WriteString("\n## What This Means for Users & Everyday Examples\n\n")
	fmt.Fprintf(&b, "%s\n\n", headline)
	b.WriteString("### What Changed:\n")
	for _, item := range spec.WhatChanged {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			fmt.Fprintf(&b, "- %s\n", trimmed)
		}
	}
	b.WriteString("\n### Real-World User Example:\n")
	fmt.Fprintf(&b, "%s\n", example)

	b.WriteString("\n## Ecosystem Layer Impact & Upgrade Guide\n\n")
	if intro := strings.TrimSpace(spec.EcosystemImpactIntro); intro != "" {
		fmt.Fprintf(&b, "%s\n\n", intro)
	}
	for _, layer := range spec.EcosystemLayers {
		name := strings.TrimSpace(layer.Layer)
		if name == "" {
			continue
		}
		badgeToken := resolveLayerBadgeToken(layer)
		if note := strings.TrimSpace(layer.VersionNote); note != "" {
			fmt.Fprintf(&b, "- **%s** %s (%s): %s\n", name, badgeToken, note, strings.TrimSpace(layer.Impact))
		} else {
			fmt.Fprintf(&b, "- **%s** %s: %s\n", name, badgeToken, strings.TrimSpace(layer.Impact))
		}
	}

	if len(spec.RemainingWork) > 0 {
		b.WriteString("\n## Remaining Work & Next Steps\n\n")
		for _, item := range spec.RemainingWork {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				fmt.Fprintf(&b, "- %s\n", trimmed)
			}
		}
	}

	md := b.String()
	if err := ValidateStandardSections(md); err != nil {
		return "", err
	}
	return md, nil
}

// ValidateStandardSections verifies that a markdown report satisfies the permanent VIBE-RUN-SUMMARY-XXX.pdf standard.
func ValidateStandardSections(markdown string) error {
	lower := strings.ToLower(markdown)
	if !strings.HasPrefix(strings.TrimSpace(markdown), "# ") && !strings.Contains(markdown, "\n# ") {
		return errors.New("missing top-level '# <Title>' heading")
	}
	if !strings.Contains(lower, "technical changes") || !strings.Contains(lower, "verification") {
		return errors.New("missing 'Technical Changes & Verification Gates' section")
	}
	if !strings.Contains(lower, "what this means for users") {
		return errors.New("missing 'What This Means for Users & Everyday Examples' section")
	}
	if !strings.Contains(lower, "what changed:") {
		return errors.New("missing 'What Changed:' subsection under user impact")
	}
	if !strings.Contains(lower, "real-world user example:") {
		return errors.New("missing 'Real-World User Example:' subsection under user impact")
	}
	if !strings.Contains(lower, "ecosystem layer impact") {
		return errors.New("missing 'Ecosystem Layer Impact & Upgrade Guide' section")
	}
	return nil
}

// GenerateSummary validates spec, builds canonical Markdown, and writes a numbered VIBE-RUN-SUMMARY-NNN.pdf under dir/specifications.
func GenerateSummary(dir string, spec RunSummarySpec) (string, error) {
	md, err := BuildSummaryMarkdown(spec)
	if err != nil {
		return "", err
	}
	return Generate(dir, strings.NewReader(md))
}

// Generate accepts a title (#), section headings (##), and plain paragraphs,
// writing a numbered VIBE-RUN-SUMMARY-NNN.pdf under dir/specifications.
func Generate(dir string, input io.Reader) (string, error) {
	body, err := readReportBody(input)
	if err != nil {
		return "", err
	}
	out, tmpName, err := renderPDFToTemp(dir, body)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmpName)
	entries, err := os.ReadDir(out)
	if err != nil {
		return "", err
	}
	var last int64
	const prefix = "VIBE-RUN-SUMMARY-"
	for _, entry := range entries {
		name := strings.ToUpper(entry.Name())
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".PDF") {
			n, e := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".PDF"), 10, 64)
			if e == nil && n > last {
				last = n
			}
		}
	}
	for n := last + 1; n > 0; n++ {
		dest := filepath.Join(out, fmt.Sprintf("%s%03d.pdf", prefix, n))
		if err = os.Link(tmpName, dest); err == nil {
			return dest, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if errors.Is(err, os.ErrPermission) {
			if copyErr := copyFileExclusive(tmpName, dest); copyErr == nil {
				return dest, nil
			} else if errors.Is(copyErr, os.ErrExist) {
				continue
			} else {
				return "", copyErr
			}
		}
		return "", err
	}
	return "", errors.New("report number exhausted")
}

// GenerateNamed writes a formatted PDF report to dir/specifications/<filename>,
// overwriting any existing file at that path atomically.
func GenerateNamed(dir, filename string, input io.Reader) (string, error) {
	body, err := readReportBody(input)
	if err != nil {
		return "", err
	}
	out, tmpName, err := renderPDFToTemp(dir, body)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(out, filepath.Base(filename))
	if err := os.Rename(tmpName, dest); err != nil {
		_ = os.Remove(tmpName)
		return "", err
	}
	return dest, nil
}

func readReportBody(input io.Reader) (string, error) {
	raw, err := io.ReadAll(input)
	if err != nil {
		return "", err
	}
	body := strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
	if body == "" {
		return "", errors.New("provide a run summary on standard input")
	}
	return body, nil
}

func renderPDFToTemp(dir, body string) (string, string, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(20, 20, 20)
	pdf.SetAutoPageBreak(true, 20)
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-14)
		pdf.SetFont("Go", "", 8.5)
		pdf.SetTextColor(71, 85, 105)
		pdf.CellFormat(0, 6, fmt.Sprintf("GRAB    /    Vibe Run Summary                                     Page %d", pdf.PageNo()), "T", 0, "L", false, 0, "")
	})
	pdf.AddPage()

	inEcosystemSection := false
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "---" {
			pdf.AddPage()
			continue
		}
		if line == "" {
			pdf.Ln(2)
			continue
		}

		switch {
		case strings.HasPrefix(line, "# "):
			title := sanitizePDFText(stripInlineMarkdown(strings.TrimPrefix(line, "# ")))
			pdf.SetTextColor(15, 23, 42)
			pdf.SetFont("Go", "B", 20)
			pdf.MultiCell(0, 9.5, title, "", "L", false)
			y := pdf.GetY() + 1.5
			pdf.SetDrawColor(4, 120, 87)
			pdf.SetLineWidth(0.7)
			pdf.Line(20, y, 190, y)
			pdf.Ln(4)

		case strings.HasPrefix(line, "## "):
			if pdf.GetY() > 246 {
				pdf.AddPage()
			}
			pdf.Ln(3)
			heading := sanitizePDFText(stripInlineMarkdown(strings.TrimPrefix(line, "## ")))
			inEcosystemSection = strings.Contains(strings.ToLower(heading), "ecosystem layer impact")
			pdf.SetTextColor(0, 93, 93)
			pdf.SetFont("Go", "B", 13.5)
			pdf.MultiCell(0, 6.8, heading, "", "L", false)
			pdf.Ln(1)

		case strings.HasPrefix(line, "### "):
			if pdf.GetY() > 256 {
				pdf.AddPage()
			}
			pdf.Ln(1.5)
			sub := sanitizePDFText(stripInlineMarkdown(strings.TrimPrefix(line, "### ")))
			pdf.SetTextColor(15, 23, 42)
			pdf.SetFont("Go", "B", 11.2)
			pdf.MultiCell(0, 5.8, sub, "", "L", false)

		case strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* "):
			item := sanitizePDFText(stripInlineMarkdown(strings.TrimSpace(line[2:])))
			if inEcosystemSection {
				if prefix, badge, rest, ok := extractCompatibilityBadge(item); ok {
					renderBadgeBullet(pdf, prefix, badge, rest)
					continue
				}
			}
			pdf.SetTextColor(37, 52, 60)
			pdf.SetFont("Go", "", 10.5)
			pdf.SetX(24)
			pdf.MultiCell(0, 5.2, "-  "+item, "", "L", false)

		default:
			clean := sanitizePDFText(stripInlineMarkdown(line))
			pdf.SetTextColor(37, 52, 60)
			if strings.HasPrefix(clean, "What Changed:") || strings.HasPrefix(clean, "Real-World User Example:") {
				pdf.SetFont("Go", "B", 10.8)
			} else {
				pdf.SetFont("Go", "", 10.5)
			}
			pdf.MultiCell(0, 5.3, clean, "", "L", false)
		}
	}

	out := filepath.Join(dir, "specifications")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", "", err
	}
	f, err := os.CreateTemp(out, ".run-report-*.tmp")
	if err != nil {
		return "", "", err
	}
	tmpName := f.Name()
	err = pdf.Output(f)
	closeErr := f.Close()
	if err != nil {
		_ = os.Remove(tmpName)
		return "", "", err
	}
	if closeErr != nil {
		_ = os.Remove(tmpName)
		return "", "", closeErr
	}
	return out, tmpName, nil
}

func stripInlineMarkdown(s string) string {
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "`", "")
	return strings.TrimSpace(s)
}

var pdfPunctuationReplacer = strings.NewReplacer(
	"\u2014", "-",
	"\u2013", "-",
	"\u2192", "->",
	"\u2190", "<-",
	"\u2022", "*",
	"\u2018", "'",
	"\u2019", "'",
	"\u201c", "\"",
	"\u201d", "\"",
	"\u2026", "...",
	"\u00a0", " ",
	"â€”", "-",
	"â€“", "-",
	"â†’", "->",
	"â€¢", "*",
	"â€˜", "'",
	"â€™", "'",
	"â€œ", "\"",
	"â€¦", "...",
)

// sanitizePDFText normalizes UTF-8 punctuation to ASCII equivalents so fpdf never emits mojibake characters.
func sanitizePDFText(s string) string {
	return pdfPunctuationReplacer.Replace(s)
}

type compatBadge struct {
	Token string
	Label string
	R     int
	G     int
	B     int
}

var compatBadges = []compatBadge{
	{Token: "[COMPATIBLE]", Label: "COMPATIBLE", R: 21, G: 128, B: 61},
	{Token: "[SLIGHTLY COMPATIBLE]", Label: "SLIGHTLY COMPATIBLE", R: 180, G: 83, B: 9},
	{Token: "[UPGRADE RECOMMENDED]", Label: "UPGRADE RECOMMENDED", R: 180, G: 83, B: 9},
	{Token: "[UPGRADE REQUIRED]", Label: "UPGRADE REQUIRED", R: 185, G: 28, B: 28},
}

func resolveLayerBadgeToken(layer EcosystemLayerImpact) string {
	norm := strings.ToUpper(strings.Trim(strings.TrimSpace(layer.Status), "[]"))
	switch norm {
	case StatusCompatible:
		return "[COMPATIBLE]"
	case StatusSlightlyCompatible:
		return "[SLIGHTLY COMPATIBLE]"
	case StatusUpgradeRecommended:
		return "[UPGRADE RECOMMENDED]"
	case StatusUpgradeRequired:
		return "[UPGRADE REQUIRED]"
	default:
		if layer.UpgradeRequired {
			return "[UPGRADE REQUIRED]"
		}
		return "[COMPATIBLE]"
	}
}

func extractCompatibilityBadge(item string) (string, compatBadge, string, bool) {
	upper := strings.ToUpper(item)
	bestIdx := -1
	var best compatBadge
	for _, b := range compatBadges {
		if idx := strings.Index(upper, b.Token); idx >= 0 && (bestIdx == -1 || idx < bestIdx) {
			bestIdx = idx
			best = b
		}
	}
	if bestIdx < 0 {
		return "", compatBadge{}, "", false
	}
	prefix := strings.TrimSpace(strings.TrimRight(item[:bestIdx], " -:"))
	rest := strings.TrimSpace(strings.TrimLeft(item[bestIdx+len(best.Token):], " -:"))
	return prefix, best, rest, true
}

func renderBadgeBullet(pdf *fpdf.Fpdf, prefix string, badge compatBadge, rest string) {
	if pdf.GetY() > 262 {
		pdf.AddPage()
	}
	y := pdf.GetY()
	x := 24.0
	if prefix != "" {
		pdf.SetFont("Go", "B", 10.2)
		pdf.SetTextColor(15, 23, 42)
		label := "-  " + prefix
		w := pdf.GetStringWidth(label) + 1.5
		pdf.SetXY(x, y)
		pdf.CellFormat(w, 5.4, label, "", 0, "L", false, 0, "")
		x += w + 1.5
	}

	pdf.SetFont("Go", "B", 7.6)
	pillW := pdf.GetStringWidth(badge.Label) + 5.2
	pillH := 4.4
	if x+pillW > 188 {
		y += 5.6
		x = 28.0
	}
	pillY := y + 0.5
	pdf.SetFillColor(badge.R, badge.G, badge.B)
	pdf.RoundedRect(x, pillY, pillW, pillH, 1.8, "1234", "F")
	pdf.SetXY(x, pillY)
	pdf.SetTextColor(255, 255, 255)
	pdf.CellFormat(pillW, pillH, badge.Label, "", 0, "C", false, 0, "")

	pdf.SetY(y + 5.6)
	if rest != "" {
		pdf.SetX(28)
		pdf.SetFont("Go", "", 10.0)
		pdf.SetTextColor(37, 52, 60)
		pdf.MultiCell(0, 5.0, rest, "", "L", false)
	}
	pdf.Ln(1.2)
}

func copyFileExclusive(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dest)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dest)
		return closeErr
	}
	return nil
}
