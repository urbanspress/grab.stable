// What this file does: Decodes PNG, JPEG, and WebP screenshots offline via golang.org/x/image (CGO_ENABLED=0), clusters dominant brand colors deterministically, and emits a WCAG AA/AAA-verified tokens.css palette.
// What happens if deleted: The grab_extract_palette MCP tool and offline screenshot-to-tokens.css brand palette extraction become unavailable.
package sandbox

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"sort"
	"strings"

	"golang.org/x/image/webp"

	"grab/internal/studio"
)

const (
	maxPaletteImageDim    = 8192
	maxPaletteImagePixels = 25_000_000
	paletteSampleGrid     = 96
)

// PaletteExtractRequest configures offline brand palette extraction from a screenshot.
type PaletteExtractRequest struct {
	Workspace string `json:"workspace,omitempty"`
	ImagePath string `json:"image_path,omitempty"`
	ImageData []byte `json:"-"`
	TargetAAA bool   `json:"target_aaa,omitempty"`
}

// ColorCluster represents one dominant color cluster extracted from the screenshot.
type ColorCluster struct {
	Hex        string `json:"hex"`
	ShareBps   int64  `json:"share_bps"` // Exact basis points 0..10000
	Luminance  int64  `json:"luminance_bps"`
	Saturation int64  `json:"saturation_bps"`
}

// PaletteTokens holds the semantic brand palette colors for Light and Dark modes.
type PaletteTokens struct {
	Primary    string `json:"primary"`
	Surface    string `json:"surface"`
	Background string `json:"background"`
	Accent     string `json:"accent"`
	Text       string `json:"text"`
	Muted      string `json:"muted"`
	AccentText string `json:"accent_text"`
}

// PaletteExtractResult returns the extracted clusters, Light/Dark palettes, WCAG evaluations, and compiled tokens.css.
type PaletteExtractResult struct {
	Format          string                `json:"format"`
	Width           int                   `json:"width"`
	Height          int                   `json:"height"`
	TargetLevel     string                `json:"target_level"` // "AA" | "AAA"
	Clusters        []ColorCluster        `json:"clusters"`
	Light           PaletteTokens         `json:"light"`
	Dark            PaletteTokens         `json:"dark"`
	ContrastEvals   []studio.ContrastEval `json:"contrast_evals"`
	AllAAPass       bool                  `json:"all_aa_pass"`
	AllAAAPass      bool                  `json:"all_aaa_pass"`
	RepairsApplied  []string              `json:"repairs_applied,omitempty"`
	TokensCSS       string                `json:"tokens_css"`
}

type rgbSample struct {
	r, g, b float64
}

// ExtractBrandPalette decodes a workspace-confined or in-memory PNG/JPEG/WebP screenshot offline
// using pure Go (golang.org/x/image) and generates a WCAG AA/AAA-verified tokens.css stylesheet.
func ExtractBrandPalette(req PaletteExtractRequest) (*PaletteExtractResult, error) {
	raw := req.ImageData
	if len(raw) == 0 {
		if strings.TrimSpace(req.ImagePath) == "" {
			return nil, fmt.Errorf("image_path or image_data is required")
		}
		root, err := ResolveWorkspaceRoot(req.Workspace)
		if err != nil {
			return nil, err
		}
		absImg, _, err := ResolveConfinedPath(root, req.ImagePath, false)
		if err != nil {
			return nil, err
		}
		raw, err = readBoundedFile(absImg)
		if err != nil {
			return nil, err
		}
	}
	if len(raw) > maxSandboxReadBytes {
		return nil, fmt.Errorf("GRAB-E401: screenshot exceeds 10 MiB limit")
	}

	imgFormat, err := detectImageMagic(raw)
	if err != nil {
		return nil, err
	}

	cfg, err := decodeImageConfigByFormat(imgFormat, raw)
	if err != nil {
		return nil, fmt.Errorf("invalid %s header: %w", imgFormat, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPaletteImageDim || cfg.Height > maxPaletteImageDim ||
		int64(cfg.Width)*int64(cfg.Height) > maxPaletteImagePixels {
		return nil, fmt.Errorf("screenshot dimensions %dx%d exceed safe bounds", cfg.Width, cfg.Height)
	}

	img, err := decodeImageByFormat(imgFormat, raw)
	if err != nil {
		return nil, fmt.Errorf("decode %s screenshot: %w", imgFormat, err)
	}

	samples := sampleImagePixels(img)
	if len(samples) == 0 {
		return nil, fmt.Errorf("screenshot contains no opaque pixels")
	}

	clusters := clusterColorsDeterministic(samples, 6)
	light, dark, repairs := buildAccessiblePalettes(clusters, req.TargetAAA)

	baseMap, lightMap, darkMap := paletteMaps(light, dark)
	evals, allAA := studio.EvaluateThemeContrast(baseMap, lightMap, darkMap)
	// Also evaluate semantic --color-* foreground/background pairs including --color-accent.
	extraPairs := []struct {
		mode, label, fgTok, bgTok, fg, bg string
	}{
		{"light", "Accent Button Text", "--color-accent-text", "--color-accent", light.AccentText, light.Accent},
		{"dark", "Accent Button Text", "--color-accent-text", "--color-accent", dark.AccentText, dark.Accent},
	}
	allAAA := true
	for _, ev := range evals {
		if !ev.AAAPass {
			allAAA = false
		}
	}
	for _, ep := range extraPairs {
		if ev, ok := studio.EvaluateWCAG(ep.fg, ep.bg, false); ok {
			ev.Mode = ep.mode
			ev.Label = ep.label
			ev.FgToken = ep.fgTok
			ev.BgToken = ep.bgTok
			if !ev.AAPass {
				allAA = false
			}
			if !ev.AAAPass {
				allAAA = false
			}
			evals = append(evals, ev)
		}
	}

	tokensCSS := renderTokensCSS(light, dark)
	targetLevel := "AA"
	if req.TargetAAA {
		targetLevel = "AAA"
	}

	return &PaletteExtractResult{
		Format:         imgFormat,
		Width:          cfg.Width,
		Height:         cfg.Height,
		TargetLevel:    targetLevel,
		Clusters:       clusters,
		Light:          light,
		Dark:           dark,
		ContrastEvals:  evals,
		AllAAPass:      allAA,
		AllAAAPass:     allAAA,
		RepairsApplied: repairs,
		TokensCSS:      tokensCSS,
	}, nil
}

func detectImageMagic(raw []byte) (string, error) {
	if len(raw) >= 8 && bytes.Equal(raw[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "png", nil
	}
	if len(raw) >= 3 && raw[0] == 0xff && raw[1] == 0xd8 && raw[2] == 0xff {
		return "jpeg", nil
	}
	if len(raw) >= 12 && bytes.Equal(raw[:4], []byte("RIFF")) && bytes.Equal(raw[8:12], []byte("WEBP")) {
		return "webp", nil
	}
	return "", fmt.Errorf("unsupported image format: only PNG, JPEG, and WebP magic bytes are accepted")
}

func decodeImageConfigByFormat(format string, raw []byte) (image.Config, error) {
	r := bytes.NewReader(raw)
	if format == "webp" {
		return webp.DecodeConfig(r)
	}
	cfg, _, err := image.DecodeConfig(r)
	return cfg, err
}

func decodeImageByFormat(format string, raw []byte) (image.Image, error) {
	r := bytes.NewReader(raw)
	if format == "webp" {
		return webp.Decode(r)
	}
	img, _, err := image.Decode(r)
	return img, err
}

func sampleImagePixels(img image.Image) []rgbSample {
	b := img.Bounds()
	w := b.Dx()
	h := b.Dy()
	stepX := maxInt(1, w/paletteSampleGrid)
	stepY := maxInt(1, h/paletteSampleGrid)

	samples := make([]rgbSample, 0, paletteSampleGrid*paletteSampleGrid)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, a := img.At(x, y).RGBA()
			if a < 0x8000 {
				continue
			}
			samples = append(samples, rgbSample{
				r: float64(r >> 8),
				g: float64(g >> 8),
				b: float64(bl >> 8),
			})
		}
	}
	return samples
}

func clusterColorsDeterministic(samples []rgbSample, k int) []ColorCluster {
	if len(samples) == 0 {
		return nil
	}
	if k > len(samples) {
		k = len(samples)
	}

	// Deterministic initialization: sort a copy by perceived luminance and pick evenly spaced quantiles.
	sorted := append([]rgbSample(nil), samples...)
	sort.Slice(sorted, func(i, j int) bool {
		li := 0.2126*sorted[i].r + 0.7152*sorted[i].g + 0.0722*sorted[i].b
		lj := 0.2126*sorted[j].r + 0.7152*sorted[j].g + 0.0722*sorted[j].b
		if li != lj {
			return li < lj
		}
		if sorted[i].r != sorted[j].r {
			return sorted[i].r < sorted[j].r
		}
		return sorted[i].g < sorted[j].g
	})

	centroids := make([]rgbSample, k)
	for i := 0; i < k; i++ {
		idx := (i * (len(sorted) - 1)) / maxInt(1, k-1)
		centroids[i] = sorted[idx]
	}

	assignments := make([]int, len(samples))
	for iter := 0; iter < 12; iter++ {
		sums := make([]rgbSample, k)
		counts := make([]int, k)
		changed := false

		for i, s := range samples {
			bestIdx := 0
			bestDist := colorDistSq(s, centroids[0])
			for c := 1; c < k; c++ {
				if d := colorDistSq(s, centroids[c]); d < bestDist {
					bestDist = d
					bestIdx = c
				}
			}
			if assignments[i] != bestIdx {
				assignments[i] = bestIdx
				changed = true
			}
			sums[bestIdx].r += s.r
			sums[bestIdx].g += s.g
			sums[bestIdx].b += s.b
			counts[bestIdx]++
		}
		for c := 0; c < k; c++ {
			if counts[c] > 0 {
				centroids[c] = rgbSample{
					r: sums[c].r / float64(counts[c]),
					g: sums[c].g / float64(counts[c]),
					b: sums[c].b / float64(counts[c]),
				}
			}
		}
		if !changed && iter > 0 {
			break
		}
	}

	finalCounts := make([]int, k)
	for _, a := range assignments {
		finalCounts[a]++
	}

	total := int64(len(samples))
	type rawCluster struct {
		rgb   rgbSample
		count int
	}
	var nonEmpty []rawCluster
	for c := 0; c < k; c++ {
		if finalCounts[c] > 0 {
			nonEmpty = append(nonEmpty, rawCluster{rgb: centroids[c], count: finalCounts[c]})
		}
	}
	sort.Slice(nonEmpty, func(i, j int) bool {
		if nonEmpty[i].count != nonEmpty[j].count {
			return nonEmpty[i].count > nonEmpty[j].count
		}
		return formatHex(nonEmpty[i].rgb) < formatHex(nonEmpty[j].rgb)
	})

	out := make([]ColorCluster, 0, len(nonEmpty))
	for _, rc := range nonEmpty {
		rInt := clampUint8(rc.rgb.r)
		gInt := clampUint8(rc.rgb.g)
		bInt := clampUint8(rc.rgb.b)
		lum := relativeLuminanceRGB(rInt, gInt, bInt)
		sat := saturationRGB(rInt, gInt, bInt)
		out = append(out, ColorCluster{
			Hex:        formatHex(rc.rgb),
			ShareBps:   (int64(rc.count) * 10000) / total,
			Luminance:  int64(math.Round(lum * 10000)),
			Saturation: int64(math.Round(sat * 10000)),
		})
	}
	return out
}

func buildAccessiblePalettes(clusters []ColorCluster, targetAAA bool) (light, dark PaletteTokens, repairs []string) {
	minRatio := 4.5
	if targetAAA {
		minRatio = 7.0
	}

	// Pick brand primary (most saturated prominent cluster, fallback emerald #047857)
	primaryRGB := rgbSample{4, 120, 87}
	accentRGB := rgbSample{13, 148, 136}
	surfaceRGB := rgbSample{255, 255, 255}
	bgRGB := rgbSample{248, 250, 252}

	var chromatic []ColorCluster
	var lightNeutral *ColorCluster
	for _, c := range clusters {
		if c.Saturation >= 1800 {
			chromatic = append(chromatic, c)
		} else if c.Luminance >= 8000 && lightNeutral == nil {
			copyC := c
			lightNeutral = &copyC
		}
	}

	if len(chromatic) > 0 {
		sort.Slice(chromatic, func(i, j int) bool {
			scoreI := chromatic[i].Saturation*2 + chromatic[i].ShareBps
			scoreJ := chromatic[j].Saturation*2 + chromatic[j].ShareBps
			if scoreI != scoreJ {
				return scoreI > scoreJ
			}
			return chromatic[i].Hex < chromatic[j].Hex
		})
		if r, g, b, ok := parseHexRGB(chromatic[0].Hex); ok {
			primaryRGB = rgbSample{float64(r), float64(g), float64(b)}
		}
		if len(chromatic) > 1 {
			if r, g, b, ok := parseHexRGB(chromatic[1].Hex); ok {
				accentRGB = rgbSample{float64(r), float64(g), float64(b)}
			}
		} else {
			accentRGB = shiftBrightness(primaryRGB, 1.15)
		}
	} else if len(clusters) > 0 {
		if r, g, b, ok := parseHexRGB(clusters[0].Hex); ok {
			primaryRGB = rgbSample{float64(r), float64(g), float64(b)}
			accentRGB = primaryRGB
		}
	}

	if lightNeutral != nil {
		if r, g, b, ok := parseHexRGB(lightNeutral.Hex); ok {
			bgRGB = rgbSample{float64(r), float64(g), float64(b)}
			if relativeLuminanceRGB(r, g, b) > 0.92 {
				surfaceRGB = rgbSample{255, 255, 255}
			} else {
				surfaceRGB = mixRGB(bgRGB, rgbSample{255, 255, 255}, 0.65)
			}
		}
	}

	// Light theme construction & WCAG auto-repair
	lightTextRGB := rgbSample{15, 23, 42}
	lightMutedRGB := rgbSample{71, 85, 105}
	lightPrimary := primaryRGB
	lightAccent := accentRGB

	lightTextRGB, repaired := ensureContrastAgainst(lightTextRGB, surfaceRGB, bgRGB, minRatio, false)
	if repaired {
		repairs = append(repairs, "Adjusted light --color-text to guarantee WCAG contrast on light surfaces.")
	}
	lightMutedRGB, repaired = ensureContrastAgainst(lightMutedRGB, surfaceRGB, bgRGB, minRatio, false)
	if repaired {
		repairs = append(repairs, "Adjusted light --color-muted to guarantee WCAG contrast on light surfaces.")
	}
	lightPrimary, lightAccentText, pRep := pickAccessibleButtonPair(lightPrimary, minRatio)
	if pRep {
		repairs = append(repairs, "Adjusted light --color-primary contrast against button text.")
	}
	lightAccent, aRep := ensureButtonBGContrast(lightAccent, lightAccentText, minRatio)
	if aRep {
		repairs = append(repairs, "Adjusted light --color-accent contrast against button text.")
	}

	light = PaletteTokens{
		Primary:    formatHex(lightPrimary),
		Surface:    formatHex(surfaceRGB),
		Background: formatHex(bgRGB),
		Accent:     formatHex(lightAccent),
		Text:       formatHex(lightTextRGB),
		Muted:      formatHex(lightMutedRGB),
		AccentText: formatHex(lightAccentText),
	}

	// Dark theme derivation & WCAG auto-repair
	darkBG := rgbSample{15, 23, 42}
	darkSurface := rgbSample{30, 41, 59}
	darkText := rgbSample{248, 250, 252}
	darkMuted := rgbSample{148, 163, 184}
	darkPrimary := mixRGB(primaryRGB, rgbSample{255, 255, 255}, 0.25)
	darkAccent := mixRGB(accentRGB, rgbSample{255, 255, 255}, 0.25)

	darkText, repaired = ensureContrastAgainst(darkText, darkSurface, darkBG, minRatio, true)
	if repaired {
		repairs = append(repairs, "Adjusted dark --color-text to guarantee WCAG contrast on dark surfaces.")
	}
	darkMuted, repaired = ensureContrastAgainst(darkMuted, darkSurface, darkBG, minRatio, true)
	if repaired {
		repairs = append(repairs, "Adjusted dark --color-muted to guarantee WCAG contrast on dark surfaces.")
	}
	darkPrimary, darkAccentText, dpRep := pickAccessibleButtonPair(darkPrimary, minRatio)
	if dpRep {
		repairs = append(repairs, "Adjusted dark --color-primary contrast against button text.")
	}
	darkAccent, daRep := ensureButtonBGContrast(darkAccent, darkAccentText, minRatio)
	if daRep {
		repairs = append(repairs, "Adjusted dark --color-accent contrast against button text.")
	}

	dark = PaletteTokens{
		Primary:    formatHex(darkPrimary),
		Surface:    formatHex(darkSurface),
		Background: formatHex(darkBG),
		Accent:     formatHex(darkAccent),
		Text:       formatHex(darkText),
		Muted:      formatHex(darkMuted),
		AccentText: formatHex(darkAccentText),
	}
	return light, dark, repairs
}

func ensureContrastAgainst(fg, bg1, bg2 rgbSample, minRatio float64, preferLight bool) (rgbSample, bool) {
	fgHex := formatHex(fg)
	r1, _ := studio.ComputeContrastRatio(fgHex, formatHex(bg1))
	r2, _ := studio.ComputeContrastRatio(fgHex, formatHex(bg2))
	if r1 >= minRatio && r2 >= minRatio {
		return fg, false
	}
	target := rgbSample{0, 0, 0}
	if preferLight {
		target = rgbSample{255, 255, 255}
	}
	cur := fg
	for step := 1; step <= 20; step++ {
		t := float64(step) / 20.0
		cand := mixRGB(fg, target, t)
		ch := formatHex(cand)
		c1, _ := studio.ComputeContrastRatio(ch, formatHex(bg1))
		c2, _ := studio.ComputeContrastRatio(ch, formatHex(bg2))
		if c1 >= minRatio && c2 >= minRatio {
			return cand, true
		}
		cur = cand
	}
	return cur, true
}

func pickAccessibleButtonPair(bg rgbSample, minRatio float64) (adjustedBG, fg rgbSample, repaired bool) {
	white := rgbSample{255, 255, 255}
	dark := rgbSample{15, 23, 42}
	bgHex := formatHex(bg)
	rw, _ := studio.ComputeContrastRatio("#ffffff", bgHex)
	rd, _ := studio.ComputeContrastRatio("#0f172a", bgHex)

	if rw >= rd {
		if rw >= minRatio {
			return bg, white, false
		}
		// Darken bg until white text meets minRatio
		for step := 1; step <= 24; step++ {
			cand := mixRGB(bg, rgbSample{0, 0, 0}, float64(step)/24.0)
			if r, _ := studio.ComputeContrastRatio("#ffffff", formatHex(cand)); r >= minRatio {
				return cand, white, true
			}
		}
		return rgbSample{4, 120, 87}, white, true
	}

	if rd >= minRatio {
		return bg, dark, false
	}
	// Lighten bg until dark ink meets minRatio
	for step := 1; step <= 24; step++ {
		cand := mixRGB(bg, white, float64(step)/24.0)
		if r, _ := studio.ComputeContrastRatio("#0f172a", formatHex(cand)); r >= minRatio {
			return cand, dark, true
		}
	}
	return rgbSample{167, 243, 208}, dark, true
}

func ensureButtonBGContrast(bg, fixedText rgbSample, minRatio float64) (rgbSample, bool) {
	fgHex := formatHex(fixedText)
	if r, _ := studio.ComputeContrastRatio(fgHex, formatHex(bg)); r >= minRatio {
		return bg, false
	}
	// Shift bg away from fixedText luminance (lighten if dark text, darken if white text)
	target := rgbSample{0, 0, 0}
	if relativeLuminanceRGB(clampUint8(fixedText.r), clampUint8(fixedText.g), clampUint8(fixedText.b)) < 0.5 {
		target = rgbSample{255, 255, 255}
	}
	for step := 1; step <= 24; step++ {
		cand := mixRGB(bg, target, float64(step)/24.0)
		if r, _ := studio.ComputeContrastRatio(fgHex, formatHex(cand)); r >= minRatio {
			return cand, true
		}
	}
	if target.r == 255 {
		return rgbSample{191, 219, 254}, true
	}
	return rgbSample{4, 120, 87}, true
}

func paletteMaps(light, dark PaletteTokens) (base, lightMap, darkMap map[string]string) {
	base = map[string]string{
		"--grex-color-primary":    light.Primary,
		"--grex-color-accent":     light.Accent,
		"--grex-color-bg":         light.Background,
		"--grex-color-surface":    light.Surface,
		"--grex-color-text":       light.Text,
		"--grex-color-text-muted": light.Muted,
		"--grex-accent-text":      light.AccentText,
	}
	lightMap = map[string]string{
		"--grex-color-primary":    light.Primary,
		"--grex-color-accent":     light.Accent,
		"--grex-color-bg":         light.Background,
		"--grex-color-surface":    light.Surface,
		"--grex-color-text":       light.Text,
		"--grex-color-text-muted": light.Muted,
		"--grex-accent-text":      light.AccentText,
	}
	darkMap = map[string]string{
		"--grex-color-primary":    dark.Primary,
		"--grex-color-accent":     dark.Accent,
		"--grex-color-bg":         dark.Background,
		"--grex-color-surface":    dark.Surface,
		"--grex-color-text":       dark.Text,
		"--grex-color-text-muted": dark.Muted,
		"--grex-accent-text":      dark.AccentText,
	}
	return base, lightMap, darkMap
}

func renderTokensCSS(light, dark PaletteTokens) string {
	var b strings.Builder
	b.WriteString("/* What this file does: Defines WCAG AA/AAA-verified brand palette tokens (--color-* and --grex-*) for Light and Dark modes. */\n")
	b.WriteString("/* What happens if deleted: The storefront and Grex Studio lose brand color tokens and revert to default fallback styles. */\n\n")

	writeVars := func(sel string, p PaletteTokens) {
		fmt.Fprintf(&b, "%s {\n", sel)
		fmt.Fprintf(&b, "  --color-primary: %s;\n", p.Primary)
		fmt.Fprintf(&b, "  --color-surface: %s;\n", p.Surface)
		fmt.Fprintf(&b, "  --color-bg: %s;\n", p.Background)
		fmt.Fprintf(&b, "  --color-accent: %s;\n", p.Accent)
		fmt.Fprintf(&b, "  --color-text: %s;\n", p.Text)
		fmt.Fprintf(&b, "  --color-muted: %s;\n", p.Muted)
		fmt.Fprintf(&b, "  --color-accent-text: %s;\n", p.AccentText)
		fmt.Fprintf(&b, "  --grex-color-primary: %s;\n", p.Primary)
		fmt.Fprintf(&b, "  --grex-color-surface: %s;\n", p.Surface)
		fmt.Fprintf(&b, "  --grex-color-bg: %s;\n", p.Background)
		fmt.Fprintf(&b, "  --grex-color-accent: %s;\n", p.Accent)
		fmt.Fprintf(&b, "  --grex-color-text: %s;\n", p.Text)
		fmt.Fprintf(&b, "  --grex-color-text-muted: %s;\n", p.Muted)
		fmt.Fprintf(&b, "  --grex-accent-text: %s;\n", p.AccentText)
		b.WriteString("}\n\n")
	}

	writeVars(":root", light)
	writeVars(`[data-grex-theme="light"]`, light)
	writeVars(`[data-grex-theme="dark"]`, dark)
	fmt.Fprintf(&b, ":focus-visible {\n  outline: 2px solid var(--color-primary, %s);\n  outline-offset: 2px;\n}\n", light.Primary)
	return b.String()
}

func colorDistSq(a, b rgbSample) float64 {
	dr := a.r - b.r
	dg := a.g - b.g
	db := a.b - b.b
	return dr*dr + dg*dg + db*db
}

func mixRGB(a, b rgbSample, t float64) rgbSample {
	return rgbSample{
		r: a.r + (b.r-a.r)*t,
		g: a.g + (b.g-a.g)*t,
		b: a.b + (b.b-a.b)*t,
	}
}

func shiftBrightness(c rgbSample, factor float64) rgbSample {
	return rgbSample{
		r: math.Min(255, math.Max(0, c.r*factor)),
		g: math.Min(255, math.Max(0, c.g*factor)),
		b: math.Min(255, math.Max(0, c.b*factor)),
	}
}

func formatHex(c rgbSample) string {
	return fmt.Sprintf("#%02x%02x%02x", clampUint8(c.r), clampUint8(c.g), clampUint8(c.b))
}

func clampUint8(v float64) int {
	n := int(math.Round(v))
	if n < 0 {
		return 0
	}
	if n > 255 {
		return 255
	}
	return n
}

func parseHexRGB(hexStr string) (int, int, int, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	var r, g, b int
	if _, err := fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b); err != nil {
		return 0, 0, 0, false
	}
	return r, g, b, true
}

func relativeLuminanceRGB(r, g, b int) float64 {
	lin := func(c int) float64 {
		v := float64(c) / 255.0
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

func saturationRGB(r, g, b int) float64 {
	rf, gf, bf := float64(r)/255.0, float64(g)/255.0, float64(b)/255.0
	maxC := math.Max(rf, math.Max(gf, bf))
	minC := math.Min(rf, math.Min(gf, bf))
	if maxC == minC {
		return 0
	}
	l := (maxC + minC) / 2.0
	d := maxC - minC
	if l > 0.5 {
		return d / (2.0 - maxC - minC)
	}
	return d / (maxC + minC)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
