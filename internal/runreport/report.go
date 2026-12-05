// Package runreport turns a prompt or phase summary into a numbered PDF.
// Removing it disables the grab report pdf command.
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

func Command(args []string, input io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("grab report pdf", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", ".", "project directory")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		flags.Usage()
		return 2
	}
	file, err := Generate(*dir, input)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintln(stdout, file)
	return 0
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
	pdf.SetMargins(22, 22, 22)
	pdf.SetAutoPageBreak(true, 22)
	pdf.AddUTF8FontFromBytes("Go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("Go", "B", gobold.TTF)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-15)
		pdf.SetFont("Go", "", 9)
		pdf.SetTextColor(70, 92, 103)
		pdf.CellFormat(0, 6, fmt.Sprintf("GRAB    /    Run summary                                      %d", pdf.PageNo()), "T", 0, "L", false, 0, "")
	})
	pdf.AddPage()
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "---" {
			pdf.AddPage()
			continue
		}
		if line == "" {
			pdf.Ln(2)
			continue
		}
		size, height, style := 11.0, 5.4, ""
		pdf.SetTextColor(37, 52, 60)
		switch {
		case strings.HasPrefix(line, "# "):
			size, height, style = 22, 10, "B"
			line = strings.TrimPrefix(line, "# ")
		case strings.HasPrefix(line, "## "):
			if pdf.GetY() > 248 {
				pdf.AddPage()
			}
			pdf.Ln(3)
			size, height, style = 14, 7, "B"
			pdf.SetTextColor(0, 93, 93)
			line = strings.TrimPrefix(line, "## ")
		}
		pdf.SetFont("Go", style, size)
		pdf.MultiCell(0, height, line, "", "L", false)
	}
	out := filepath.Join(dir, "specifications")
	if err := os.MkdirAll(out, 0755); err != nil {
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
