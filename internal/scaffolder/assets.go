package scaffolder

import _ "embed"

//go:embed assets/grex.js
var embeddedGrexJS []byte

//go:embed assets/tokens.css
var embeddedGrexTokensCSS []byte

//go:embed assets/grex.elements.json
var embeddedGrexElementsJSON []byte

// EmbeddedGrexJS returns a copy of the frozen Grex JS v1.0.0 module bytes.
func EmbeddedGrexJS() []byte {
	return append([]byte(nil), embeddedGrexJS...)
}

// EmbeddedGrexTokensCSS returns a copy of the frozen Grex design tokens CSS bytes.
func EmbeddedGrexTokensCSS() []byte {
	return append([]byte(nil), embeddedGrexTokensCSS...)
}
