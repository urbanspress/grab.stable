// What this file does: Parses and compiles tokens.css (--grex-*) and builder.css (.grex-c-* with :hover/:focus states) and computes Light/Dark WCAG AA/AAA contrast ratios.
// What happens if deleted: The CSS Class & Token Manager and real-time WCAG AA/AAA contrast meter in grab current app stop working.
package studio

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ContrastEval holds exact WCAG 2.1 contrast ratio and AA/AAA pass status for a foreground/background pair.
type ContrastEval struct {
	Label      string  `json:"label"`
	Mode       string  `json:"mode"`
	FgToken    string  `json:"fg_token"`
	BgToken    string  `json:"bg_token"`
	FgColor    string  `json:"fg_color"`
	BgColor    string  `json:"bg_color"`
	Ratio      float64 `json:"ratio"`
	AAPass     bool    `json:"aa_pass"`
	AALarge    bool    `json:"aa_large_pass"`
	AAAPass    bool    `json:"aaa_pass"`
	AAALarge   bool    `json:"aaa_large_pass"`
	Level      string  `json:"level"` // "AAA" | "AA" | "AA-Large" | "FAIL"
	StatusText string  `json:"status_text"`
}

// ClassRule holds declarations per breakpoint and interactive pseudo-state for one .grex-c-* class.
type ClassRule struct {
	Base         map[string]string `json:"base,omitempty"`
	Hover        map[string]string `json:"hover,omitempty"`
	Focus        map[string]string `json:"focus,omitempty"`
	FocusVisible map[string]string `json:"focus_visible,omitempty"`
	Active       map[string]string `json:"active,omitempty"`
	Tablet       map[string]string `json:"tablet,omitempty"`
	Mobile       map[string]string `json:"mobile,omitempty"`
}

// CSSState represents the editable tokens.css and builder.css state plus live WCAG contrast audit.
type CSSState struct {
	TokensPath   string               `json:"tokens_path"`
	BuilderPath  string               `json:"builder_path"`
	BaseTokens   map[string]string    `json:"base_tokens"`
	LightTokens  map[string]string    `json:"light_tokens"`
	DarkTokens   map[string]string    `json:"dark_tokens"`
	Classes      map[string]ClassRule `json:"classes"`
	Contrast     []ContrastEval       `json:"contrast"`
	AllAAPass    bool                 `json:"all_aa_pass"`
	CompiledCSS  string               `json:"compiled_css"`
	TokensCSS    string               `json:"tokens_css"`
}

var defaultBaseTokens = map[string]string{
	"--grex-color-primary":    "#047857",
	"--grex-color-secondary":  "#0f172a",
	"--grex-color-accent":     "#0d9488",
	"--grex-color-bg":         "#f8fafc",
	"--grex-color-surface":    "#ffffff",
	"--grex-color-surface-1":  "#ffffff",
	"--grex-color-surface-2":  "#f1f5f9",
	"--grex-color-text":       "#0f172a",
	"--grex-color-text-muted": "#475569",
	"--grex-color-border":     "#cbd5e1",
	"--grex-accent-text":      "#ffffff",
	"--grex-focus-ring":       "2px solid #059669",
	"--grex-radius-md":        "0.5rem",
	"--grex-space-4":          "1rem",
}

var defaultLightTokens = map[string]string{
	"--grex-color-primary":    "#047857",
	"--grex-color-bg":         "#f8fafc",
	"--grex-color-surface":    "#ffffff",
	"--grex-color-text":       "#0f172a",
	"--grex-color-text-muted": "#475569",
	"--grex-accent-text":      "#ffffff",
}

var defaultDarkTokens = map[string]string{
	"--grex-color-primary":    "#10b981",
	"--grex-color-bg":         "#0f172a",
	"--grex-color-surface":    "#1e293b",
	"--grex-color-text":       "#f8fafc",
	"--grex-color-text-muted": "#94a3b8",
	"--grex-accent-text":      "#0f172a",
}

var (
	tokenNameRe = regexp.MustCompile(`^--grex-[a-z0-9-]+$`)
	classSlugRe = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	cssPropRe   = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
)

// ResolveCSSPaths finds the project's tokens.css and builder.css relative paths (defaulting to public/grex/...).
func ResolveCSSPaths(activeRoot string) (tokensRel, builderRel string) {
	tokenCandidates := []string{"public/grex/tokens.css", "theme/assets/tokens.css", "public/theme/tokens.css", "tokens.css"}
	builderCandidates := []string{"public/grex/builder.css", "theme/assets/builder.css", "public/theme/builder.css", "builder.css"}
	for _, c := range tokenCandidates {
		if _, err := os.Stat(filepath.Join(activeRoot, filepath.FromSlash(c))); err == nil {
			tokensRel = c
			break
		}
	}
	if tokensRel == "" {
		tokensRel = "public/grex/tokens.css"
	}
	for _, c := range builderCandidates {
		if _, err := os.Stat(filepath.Join(activeRoot, filepath.FromSlash(c))); err == nil {
			builderRel = c
			break
		}
	}
	if builderRel == "" {
		builderRel = "public/grex/builder.css"
	}
	return tokensRel, builderRel
}

// LoadCSSState parses active tokens.css and builder.css into a structured CSSState with live WCAG contrast evaluations.
func LoadCSSState(activeRoot string) *CSSState {
	tokensRel, builderRel := ResolveCSSPaths(activeRoot)
	state := &CSSState{
		TokensPath:  tokensRel,
		BuilderPath: builderRel,
		BaseTokens:  copyStringMap(defaultBaseTokens),
		LightTokens: copyStringMap(defaultLightTokens),
		DarkTokens:  copyStringMap(defaultDarkTokens),
		Classes:     map[string]ClassRule{},
	}

	if raw, err := readBoundedStudioFile(filepath.Join(activeRoot, filepath.FromSlash(tokensRel))); err == nil {
		parseTokensCSSInto(string(raw), state)
	}
	if raw, err := readBoundedStudioFile(filepath.Join(activeRoot, filepath.FromSlash(builderRel))); err == nil {
		parseBuilderCSSInto(string(raw), state)
	}

	state.Contrast, state.AllAAPass = EvaluateThemeContrast(state.BaseTokens, state.LightTokens, state.DarkTokens)
	state.TokensCSS, _ = CompileTokensCSS(state.BaseTokens, state.LightTokens, state.DarkTokens)
	state.CompiledCSS, _ = CompileBuilderCSS(state.TokensCSS, state.Classes)
	return state
}

func parseTokensCSSInto(css string, state *CSSState) {
	blocks := extractCSSBlocks(css)
	for _, blk := range blocks {
		sel := strings.TrimSpace(blk.selector)
		switch {
		case sel == ":root":
			for k, v := range blk.decls {
				if strings.HasPrefix(k, "--grex-") {
					state.BaseTokens[k] = v
				}
			}
		case strings.Contains(sel, `data-grex-theme="light"`):
			for k, v := range blk.decls {
				if strings.HasPrefix(k, "--grex-") {
					state.LightTokens[k] = v
				}
			}
		case strings.Contains(sel, `data-grex-theme="dark"`):
			for k, v := range blk.decls {
				if strings.HasPrefix(k, "--grex-") {
					state.DarkTokens[k] = v
				}
			}
		}
	}
}

func parseBuilderCSSInto(css string, state *CSSState) {
	// Parse top-level blocks and @media blocks cleanly.
	for _, blk := range extractCSSBlocks(css) {
		sel := strings.TrimSpace(blk.selector)
		if strings.HasPrefix(sel, "@media") {
			bp := "tablet"
			if strings.Contains(sel, "767px") || strings.Contains(sel, "640px") {
				bp = "mobile"
			}
			for _, inner := range extractCSSBlocks(blk.rawBody) {
				applyClassBlock(state.Classes, inner.selector, bp, inner.decls)
			}
			continue
		}
		applyClassBlock(state.Classes, sel, "", blk.decls)
	}
}

func applyClassBlock(classes map[string]ClassRule, selector, mediaBP string, decls map[string]string) {
	sel := strings.TrimSpace(selector)
	if !strings.HasPrefix(sel, ".grex-c-") || len(decls) == 0 {
		return
	}
	rest := strings.TrimPrefix(sel, ".grex-c-")
	stateKey := "base"
	if mediaBP != "" {
		stateKey = mediaBP
	}
	if idx := strings.IndexByte(rest, ':'); idx >= 0 {
		pseudo := strings.ToLower(strings.TrimSpace(rest[idx+1:]))
		rest = strings.TrimSpace(rest[:idx])
		switch pseudo {
		case "hover", "focus", "focus-visible", "active":
			stateKey = pseudo
		default:
			return
		}
	}
	if !classSlugRe.MatchString(rest) {
		return
	}
	rule := classes[rest]
	switch stateKey {
	case "base":
		rule.Base = mergeMaps(rule.Base, decls)
	case "hover":
		rule.Hover = mergeMaps(rule.Hover, decls)
	case "focus":
		rule.Focus = mergeMaps(rule.Focus, decls)
	case "focus-visible":
		rule.FocusVisible = mergeMaps(rule.FocusVisible, decls)
	case "active":
		rule.Active = mergeMaps(rule.Active, decls)
	case "tablet":
		rule.Tablet = mergeMaps(rule.Tablet, decls)
	case "mobile":
		rule.Mobile = mergeMaps(rule.Mobile, decls)
	}
	classes[rest] = rule
}

type cssBlock struct {
	selector string
	rawBody  string
	decls    map[string]string
}

func extractCSSBlocks(css string) []cssBlock {
	var blocks []cssBlock
	i := 0
	n := len(css)
	for i < n {
		// Skip comments
		if i+1 < n && css[i] == '/' && css[i+1] == '*' {
			end := strings.Index(css[i+2:], "*/")
			if end < 0 {
				break
			}
			i += end + 4
			continue
		}
		openIdx := strings.IndexByte(css[i:], '{')
		if openIdx < 0 {
			break
		}
		sel := strings.TrimSpace(css[i : i+openIdx])
		startBody := i + openIdx + 1
		depth := 1
		j := startBody
		for j < n && depth > 0 {
			if css[j] == '{' {
				depth++
			} else if css[j] == '}' {
				depth--
			}
			j++
		}
		if depth != 0 {
			break
		}
		rawBody := css[startBody : j-1]
		decls := map[string]string{}
		if !strings.HasPrefix(sel, "@media") {
			for _, part := range strings.Split(rawBody, ";") {
				colon := strings.IndexByte(part, ':')
				if colon <= 0 {
					continue
				}
				prop := strings.ToLower(strings.TrimSpace(part[:colon]))
				val := strings.TrimSpace(part[colon+1:])
				if prop != "" && val != "" && validateCSSValue(val) == nil {
					decls[prop] = val
				}
			}
		}
		blocks = append(blocks, cssBlock{selector: sel, rawBody: rawBody, decls: decls})
		i = j
	}
	return blocks
}

// ValidateTokenMap validates --grex-* token names and safe CSS values (GREX-SEC-003).
func ValidateTokenMap(tokens map[string]string) error {
	for k, v := range tokens {
		cleanKey := strings.ToLower(strings.TrimSpace(k))
		if !tokenNameRe.MatchString(cleanKey) {
			return fmt.Errorf("GREX-SEC-003: invalid design token name %q", k)
		}
		if err := validateCSSValue(v); err != nil {
			return fmt.Errorf("GREX-SEC-003: invalid value for %s: %w", cleanKey, err)
		}
	}
	return nil
}

// ValidateClassRegistry validates all .grex-c-* class names, properties, and values against CSS injection bans.
func ValidateClassRegistry(classes map[string]ClassRule) error {
	for name, rule := range classes {
		if !classSlugRe.MatchString(name) {
			return fmt.Errorf("GREX-SEC-003: invalid class name %q", name)
		}
		for _, m := range []map[string]string{rule.Base, rule.Hover, rule.Focus, rule.FocusVisible, rule.Active, rule.Tablet, rule.Mobile} {
			for prop, val := range m {
				cleanProp := strings.ToLower(strings.TrimSpace(prop))
				if !cssPropRe.MatchString(cleanProp) {
					return fmt.Errorf("GREX-SEC-003: invalid CSS property %q in .grex-c-%s", prop, name)
				}
				if err := validateCSSValue(val); err != nil {
					return fmt.Errorf("GREX-SEC-003: unsafe CSS value in .grex-c-%s (%s): %w", name, cleanProp, err)
				}
			}
		}
	}
	return nil
}

func validateCSSValue(val string) error {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return fmt.Errorf("empty CSS value")
	}
	lower := strings.ToLower(trimmed)
	for _, banned := range []string{"javascript:", "vbscript:", "expression(", "<script", "@import", "url(data:"} {
		if strings.Contains(lower, banned) {
			return fmt.Errorf("forbidden CSS expression %q", banned)
		}
	}
	if strings.ContainsAny(trimmed, "{};<>") {
		return fmt.Errorf("forbidden CSS delimiter")
	}
	return nil
}

// CompileTokensCSS deterministically renders tokens.css from base, light, and dark maps.
func CompileTokensCSS(base, light, dark map[string]string) (string, error) {
	for _, m := range []map[string]string{base, light, dark} {
		if err := ValidateTokenMap(m); err != nil {
			return "", err
		}
	}
	var sb strings.Builder
	writeBlock := func(sel string, m map[string]string) {
		if len(m) == 0 {
			return
		}
		keys := sortedMapKeys(m)
		sb.WriteString(sel)
		sb.WriteString(" {\n")
		for _, k := range keys {
			sb.WriteString("  ")
			sb.WriteString(strings.ToLower(strings.TrimSpace(k)))
			sb.WriteString(": ")
			sb.WriteString(strings.TrimSpace(m[k]))
			sb.WriteString(";\n")
		}
		sb.WriteString("}\n\n")
	}
	writeBlock(":root", base)
	writeBlock(`[data-grex-theme="light"]`, light)
	writeBlock(`[data-grex-theme="dark"]`, dark)
	focusRing := base["--grex-focus-ring"]
	if focusRing == "" {
		focusRing = "2px solid #059669"
	}
	sb.WriteString(fmt.Sprintf(":focus-visible {\n  outline: var(--grex-focus-ring, %s);\n  outline-offset: 2px;\n}\n", focusRing))
	return sb.String(), nil
}

// CompileBuilderCSS deterministically compiles tokens + .grex-c-* rules across states and breakpoints.
func CompileBuilderCSS(tokensCSS string, classes map[string]ClassRule) (string, error) {
	if err := ValidateClassRegistry(classes); err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("/* Compiled Grex Visual Studio & Builder CSS */\n")
	if strings.TrimSpace(tokensCSS) != "" {
		sb.WriteString(strings.TrimSpace(tokensCSS))
		sb.WriteString("\n\n")
	}

	names := make([]string, 0, len(classes))
	for name := range classes {
		names = append(names, name)
	}
	sort.Strings(names)

	var tabletRules []string
	var mobileRules []string

	formatDecls := func(indent string, decls map[string]string) string {
		keys := sortedMapKeys(decls)
		var out strings.Builder
		for _, k := range keys {
			out.WriteString(indent)
			out.WriteString(strings.ToLower(strings.TrimSpace(k)))
			out.WriteString(": ")
			out.WriteString(strings.TrimSpace(decls[k]))
			out.WriteString(";\n")
		}
		return out.String()
	}

	for _, name := range names {
		rule := classes[name]
		sel := ".grex-c-" + name
		for _, pair := range []struct {
			suffix string
			decls  map[string]string
		}{
			{"", rule.Base},
			{":hover", rule.Hover},
			{":focus", rule.Focus},
			{":focus-visible", rule.FocusVisible},
			{":active", rule.Active},
		} {
			if len(pair.decls) == 0 {
				continue
			}
			sb.WriteString(sel + pair.suffix + " {\n")
			sb.WriteString(formatDecls("  ", pair.decls))
			sb.WriteString("}\n\n")
		}
		if len(rule.Tablet) > 0 {
			tabletRules = append(tabletRules, "  "+sel+" {\n"+formatDecls("    ", rule.Tablet)+"  }")
		}
		if len(rule.Mobile) > 0 {
			mobileRules = append(mobileRules, "  "+sel+" {\n"+formatDecls("    ", rule.Mobile)+"  }")
		}
	}

	if len(tabletRules) > 0 {
		sb.WriteString("@media (max-width: 1024px) {\n")
		sb.WriteString(strings.Join(tabletRules, "\n"))
		sb.WriteString("\n}\n\n")
	}
	if len(mobileRules) > 0 {
		sb.WriteString("@media (max-width: 767px) {\n")
		sb.WriteString(strings.Join(mobileRules, "\n"))
		sb.WriteString("\n}\n")
	}
	return sb.String(), nil
}

// EvaluateThemeContrast checks standard Light and Dark token pairs against WCAG AA and AAA thresholds.
func EvaluateThemeContrast(base, light, dark map[string]string) ([]ContrastEval, bool) {
	evals := make([]ContrastEval, 0, 10)
	allPass := true

	for _, mode := range []string{"light", "dark"} {
		resolved := copyStringMap(base)
		if mode == "light" {
			for k, v := range light {
				resolved[k] = v
			}
		} else {
			for k, v := range dark {
				resolved[k] = v
			}
		}
		pairs := [][3]string{
			{"--grex-color-text", "--grex-color-bg", "Body Text on Background"},
			{"--grex-color-text", "--grex-color-surface", "Body Text on Surface"},
			{"--grex-color-text-muted", "--grex-color-bg", "Muted Text on Background"},
			{"--grex-color-text-muted", "--grex-color-surface", "Muted Text on Surface"},
			{"--grex-accent-text", "--grex-color-primary", "Primary Button Text"},
		}
		for _, p := range pairs {
			fg := resolved[p[0]]
			bg := resolved[p[1]]
			if fg == "" || bg == "" {
				continue
			}
			ev, ok := EvaluateWCAG(fg, bg, false)
			if !ok {
				continue
			}
			ev.Label = p[2]
			ev.Mode = mode
			ev.FgToken = p[0]
			ev.BgToken = p[1]
			if !ev.AAPass {
				allPass = false
			}
			evals = append(evals, ev)
		}
	}
	return evals, allPass
}

// EvaluateWCAG computes WCAG 2.1 contrast ratio and AA/AAA badges for two CSS color strings.
func EvaluateWCAG(fgColor, bgColor string, largeText bool) (ContrastEval, bool) {
	ratio, ok := ComputeContrastRatio(fgColor, bgColor)
	if !ok {
		return ContrastEval{}, false
	}
	aaMin := 4.5
	aaaMin := 7.0
	if largeText {
		aaMin = 3.0
		aaaMin = 4.5
	}
	aaPass := ratio >= aaMin
	aaaPass := ratio >= aaaMin
	level := "FAIL"
	if aaaPass {
		level = "AAA"
	} else if aaPass {
		level = "AA"
	} else if ratio >= 3.0 {
		level = "AA-Large"
	}
	return ContrastEval{
		FgColor:    strings.TrimSpace(fgColor),
		BgColor:    strings.TrimSpace(bgColor),
		Ratio:      ratio,
		AAPass:     aaPass,
		AALarge:    ratio >= 3.0,
		AAAPass:    aaaPass,
		AAALarge:   ratio >= 4.5,
		Level:      level,
		StatusText: fmt.Sprintf("%.2f:1 (%s)", ratio, level),
	}, true
}

// ComputeContrastRatio calculates WCAG 2.1 contrast ratio (1.00..21.00) matching grex.js.
func ComputeContrastRatio(fgColor, bgColor string) (float64, bool) {
	fgR, fgG, fgB, ok1 := parseCSSColor(fgColor)
	bgR, bgG, bgB, ok2 := parseCSSColor(bgColor)
	if !ok1 || !ok2 {
		return 0, false
	}
	l1 := relLum(fgR, fgG, fgB)
	l2 := relLum(bgR, bgG, bgB)
	lighter := math.Max(l1, l2)
	darker := math.Min(l1, l2)
	ratio := (lighter + 0.05) / (darker + 0.05)
	return math.Round(ratio*100) / 100, true
}

func relLum(r, g, b int) float64 {
	return 0.2126*linearizeChan(r) + 0.7152*linearizeChan(g) + 0.0722*linearizeChan(b)
}

func linearizeChan(c int) float64 {
	v := float64(c) / 255.0
	if v <= 0.03928 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func parseCSSColor(raw string) (int, int, int, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if strings.HasPrefix(s, "#") {
		hexStr := s[1:]
		if len(hexStr) == 3 {
			r, err1 := strconv.ParseInt(string([]byte{hexStr[0], hexStr[0]}), 16, 32)
			g, err2 := strconv.ParseInt(string([]byte{hexStr[1], hexStr[1]}), 16, 32)
			b, err3 := strconv.ParseInt(string([]byte{hexStr[2], hexStr[2]}), 16, 32)
			if err1 == nil && err2 == nil && err3 == nil {
				return int(r), int(g), int(b), true
			}
			return 0, 0, 0, false
		}
		if len(hexStr) == 6 {
			r, err1 := strconv.ParseInt(hexStr[0:2], 16, 32)
			g, err2 := strconv.ParseInt(hexStr[2:4], 16, 32)
			b, err3 := strconv.ParseInt(hexStr[4:6], 16, 32)
			if err1 == nil && err2 == nil && err3 == nil {
				return int(r), int(g), int(b), true
			}
		}
		return 0, 0, 0, false
	}
	if strings.HasPrefix(s, "rgb(") || strings.HasPrefix(s, "rgba(") {
		inner := strings.TrimSuffix(s[strings.IndexByte(s, '(')+1:], ")")
		parts := strings.Split(inner, ",")
		if len(parts) >= 3 {
			r, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			g, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			b, err3 := strconv.Atoi(strings.TrimSpace(parts[2]))
			if err1 == nil && err2 == nil && err3 == nil {
				return clampByte(r), clampByte(g), clampByte(b), true
			}
		}
	}
	return 0, 0, 0, false
}

func clampByte(v int) int {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func copyStringMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func mergeMaps(dst, src map[string]string) map[string]string {
	if dst == nil {
		dst = map[string]string{}
	}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func sortedMapKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
