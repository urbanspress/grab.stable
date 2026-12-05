// What this file does: Parses .grab.html templates into a semantic HTML5 AST, protects {identifier} bindings during inline edits, enforces zero-div/zero-inline-style purity, and serializes canonical HTML.
// What happens if deleted: The Elementor-style Visual .grab.html Structure View cannot parse, edit, reorder, validate, or save templates.
package studio

import (
	"fmt"
	"html"
	"regexp"
	"strings"

	"grab/internal/template"
)

// TextSegment represents either editable static text or a protected {identifier} GRAB template binding.
type TextSegment struct {
	Kind string `json:"kind"` // "static" | "binding"
	Text string `json:"text"`
	Name string `json:"name,omitempty"`
}

// TemplateAttr represents a sanitized HTML attribute on a semantic node.
type TemplateAttr struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// TemplateNode represents a semantic HTML5 element or text node in a .grab.html template.
type TemplateNode struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"` // "document" | "element" | "text"
	Tag      string          `json:"tag,omitempty"`
	Attrs    []TemplateAttr  `json:"attrs,omitempty"`
	Classes  []string        `json:"classes,omitempty"`
	Text     string          `json:"text,omitempty"`
	Segments []TextSegment   `json:"segments,omitempty"`
	Children []*TemplateNode `json:"children,omitempty"`
}

// TemplateAudit summarizes DOM purity and security checks on a parsed .grab.html template.
type TemplateAudit struct {
	OK               bool     `json:"ok"`
	DivCount         int      `json:"div_count"`
	InlineStyleCount int      `json:"inline_style_count"`
	ForbiddenTags    []string `json:"forbidden_tags,omitempty"`
	UnsafeAttrs      []string `json:"unsafe_attrs,omitempty"`
	UnsafeURLs       []string `json:"unsafe_urls,omitempty"`
	Bindings         []string `json:"bindings"`
	Errors           []string `json:"errors,omitempty"`
}

// ParsedTemplate bundles the full semantic AST, landmark outline, and DOM audit.
type ParsedTemplate struct {
	HasDoctype bool           `json:"has_doctype"`
	Doctype    string         `json:"doctype,omitempty"`
	Root       *TemplateNode  `json:"root"`
	Landmarks  []TemplateNode `json:"landmarks"`
	Audit      TemplateAudit  `json:"audit"`
}

var voidHTMLTags = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

var semanticLandmarks = map[string]bool{
	"header": true, "nav": true, "main": true, "section": true,
	"article": true, "aside": true, "fieldset": true, "table": true,
	"footer": true, "form": true, "figure": true, "details": true,
	"dialog": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "p": true, "ul": true, "ol": true,
}

var bindingInterpRe = regexp.MustCompile(`\{\{|\}\}|\{([a-zA-Z_][a-zA-Z0-9_]*(?:\.[a-zA-Z_][a-zA-Z0-9_]*)*)\}`)

// ParseTemplateAST parses raw .grab.html source into a deterministic semantic node tree and runs DOM purity checks.
func ParseTemplateAST(source string) (*ParsedTemplate, error) {
	root := &TemplateNode{
		ID:   "doc-root",
		Kind: "document",
		Tag:  "#document",
	}
	parsed := &ParsedTemplate{
		Root: root,
		Audit: TemplateAudit{
			OK:       true,
			Bindings: []string{},
		},
	}

	stack := []*TemplateNode{root}
	nextID := 0
	genID := func(prefix string) string {
		nextID++
		return fmt.Sprintf("%s-%d", prefix, nextID)
	}

	i := 0
	n := len(source)
	for i < n {
		if source[i] == '<' {
			// Comment
			if strings.HasPrefix(source[i:], "<!--") {
				end := strings.Index(source[i+4:], "-->")
				if end < 0 {
					i = n
				} else {
					i = i + 4 + end + 3
				}
				continue
			}
			// Doctype
			if len(source[i:]) >= 9 && strings.EqualFold(source[i:i+9], "<!doctype") {
				end := strings.IndexByte(source[i:], '>')
				if end < 0 {
					return nil, fmt.Errorf("unterminated <!doctype> declaration")
				}
				parsed.HasDoctype = true
				parsed.Doctype = strings.TrimSpace(source[i : i+end+1])
				i += end + 1
				continue
			}
			// End tag
			if strings.HasPrefix(source[i:], "</") {
				end := strings.IndexByte(source[i:], '>')
				if end < 0 {
					return nil, fmt.Errorf("unterminated closing tag")
				}
				tagName := strings.ToLower(strings.TrimSpace(source[i+2 : i+end]))
				for idx := len(stack) - 1; idx >= 1; idx-- {
					if stack[idx].Tag == tagName {
						stack = stack[:idx]
						break
					}
				}
				i += end + 1
				continue
			}
			// Start tag
			tagEnd, tagName, attrs, selfClosing, ok := parseStartTag(source, i)
			if !ok {
				// Treat stray '<' as text
				appendTextNode(stack[len(stack)-1], "<", genID)
				i++
				continue
			}
			node := &TemplateNode{
				ID:    genID(tagName),
				Kind:  "element",
				Tag:   tagName,
				Attrs: attrs,
			}
			for _, a := range attrs {
				if strings.EqualFold(a.Name, "class") {
					for _, cls := range strings.Fields(a.Value) {
						node.Classes = append(node.Classes, cls)
					}
				}
				if strings.EqualFold(a.Name, "id") && strings.TrimSpace(a.Value) != "" {
					node.ID = strings.TrimSpace(a.Value)
				}
			}
			parent := stack[len(stack)-1]
			parent.Children = append(parent.Children, node)
			i = tagEnd

			if tagName == "script" || tagName == "style" {
				// Consume until matching close tag
				closeMarker := "</" + tagName
				restLower := strings.ToLower(source[i:])
				idx := strings.Index(restLower, closeMarker)
				if idx >= 0 {
					rawInner := source[i : i+idx]
					if strings.TrimSpace(rawInner) != "" {
						appendTextNode(node, rawInner, genID)
					}
					gt := strings.IndexByte(source[i+idx:], '>')
					if gt >= 0 {
						i = i + idx + gt + 1
					} else {
						i = n
					}
				}
				continue
			}

			if !selfClosing && !voidHTMLTags[tagName] {
				stack = append(stack, node)
			}
			continue
		}

		nextLT := strings.IndexByte(source[i:], '<')
		var textChunk string
		if nextLT < 0 {
			textChunk = source[i:]
			i = n
		} else {
			textChunk = source[i : i+nextLT]
			i += nextLT
		}
		if strings.TrimSpace(textChunk) != "" {
			appendTextNode(stack[len(stack)-1], textChunk, genID)
		}
	}

	auditAndCollect(parsed.Root, parsed)
	return parsed, nil
}

func parseStartTag(source string, start int) (endIdx int, tagName string, attrs []TemplateAttr, selfClosing bool, ok bool) {
	n := len(source)
	i := start + 1
	for i < n && isSpaceByte(source[i]) {
		i++
	}
	nameStart := i
	for i < n && isTagNameChar(source[i]) {
		i++
	}
	if i == nameStart {
		return 0, "", nil, false, false
	}
	tagName = strings.ToLower(source[nameStart:i])

	for i < n {
		for i < n && isSpaceByte(source[i]) {
			i++
		}
		if i >= n {
			return 0, "", nil, false, false
		}
		if source[i] == '>' {
			return i + 1, tagName, attrs, selfClosing, true
		}
		if strings.HasPrefix(source[i:], "/>") {
			return i + 2, tagName, attrs, true, true
		}

		attrStart := i
		for i < n && !isSpaceByte(source[i]) && source[i] != '=' && source[i] != '>' && !strings.HasPrefix(source[i:], "/>") {
			i++
		}
		attrName := strings.TrimSpace(source[attrStart:i])
		if attrName == "" {
			i++
			continue
		}
		for i < n && isSpaceByte(source[i]) {
			i++
		}
		attrVal := ""
		if i < n && source[i] == '=' {
			i++
			for i < n && isSpaceByte(source[i]) {
				i++
			}
			if i < n && (source[i] == '"' || source[i] == '\'') {
				quote := source[i]
				i++
				valStart := i
				for i < n && source[i] != quote {
					i++
				}
				attrVal = html.UnescapeString(source[valStart:i])
				if i < n && source[i] == quote {
					i++
				}
			} else {
				valStart := i
				for i < n && !isSpaceByte(source[i]) && source[i] != '>' {
					i++
				}
				attrVal = html.UnescapeString(source[valStart:i])
			}
		}
		attrs = append(attrs, TemplateAttr{Name: attrName, Value: attrVal})
	}
	return 0, "", nil, false, false
}

func appendTextNode(parent *TemplateNode, raw string, genID func(string) string) {
	decoded := html.UnescapeString(raw)
	trimmed := strings.TrimSpace(decoded)
	if trimmed == "" {
		return
	}
	segments := SplitTextSegments(trimmed)
	parent.Children = append(parent.Children, &TemplateNode{
		ID:       genID("txt"),
		Kind:     "text",
		Text:     trimmed,
		Segments: segments,
	})
}

// SplitTextSegments splits template text into editable static segments and protected {identifier} binding tokens.
func SplitTextSegments(text string) []TextSegment {
	var segments []TextSegment
	matches := bindingInterpRe.FindAllStringSubmatchIndex(text, -1)
	cursor := 0
	for _, m := range matches {
		if m[0] > cursor {
			segments = append(segments, TextSegment{
				Kind: "static",
				Text: text[cursor:m[0]],
			})
		}
		token := text[m[0]:m[1]]
		if token == "{{" || token == "}}" {
			segments = append(segments, TextSegment{
				Kind: "static",
				Text: token,
			})
		} else {
			name := text[m[2]:m[3]]
			segments = append(segments, TextSegment{
				Kind: "binding",
				Text: token,
				Name: name,
			})
		}
		cursor = m[1]
	}
	if cursor < len(text) {
		segments = append(segments, TextSegment{
			Kind: "static",
			Text: text[cursor:],
		})
	}
	return segments
}

func auditAndCollect(node *TemplateNode, parsed *ParsedTemplate) {
	if node == nil {
		return
	}
	bindingSeen := map[string]bool{}
	for _, b := range parsed.Audit.Bindings {
		bindingSeen[b] = true
	}

	var walk func(n *TemplateNode)
	walk = func(n *TemplateNode) {
		if n.Kind == "text" {
			for _, seg := range n.Segments {
				if seg.Kind == "binding" && seg.Name != "" && !bindingSeen[seg.Name] {
					bindingSeen[seg.Name] = true
					parsed.Audit.Bindings = append(parsed.Audit.Bindings, seg.Name)
				}
			}
			return
		}
		if n.Kind == "element" {
			if n.Tag == "div" {
				parsed.Audit.DivCount++
				parsed.Audit.Errors = append(parsed.Audit.Errors, fmt.Sprintf("Forbidden <div> element on node %s", n.ID))
			}
			if n.Tag == "script" || n.Tag == "iframe" || n.Tag == "object" || n.Tag == "style" {
				// Allow <script type="module" src="/...">? In .grab.html studio views we reject raw inline scripts/styles.
				// Wait: view templates like studio.grab.html load external module scripts; flag only inline <style> or dangerous embed tags, or if inline script has content.
				if n.Tag == "iframe" || n.Tag == "object" || n.Tag == "style" || (n.Tag == "script" && len(n.Children) > 0) {
					parsed.Audit.ForbiddenTags = append(parsed.Audit.ForbiddenTags, n.Tag)
					parsed.Audit.Errors = append(parsed.Audit.Errors, fmt.Sprintf("Forbidden <%s> tag on node %s", n.Tag, n.ID))
				}
			}
			for _, a := range n.Attrs {
				lower := strings.ToLower(a.Name)
				if lower == "style" {
					parsed.Audit.InlineStyleCount++
					parsed.Audit.Errors = append(parsed.Audit.Errors, fmt.Sprintf("Forbidden inline style=\"\" attribute on <%s> (%s)", n.Tag, n.ID))
				}
				if strings.HasPrefix(lower, "on") || lower == "srcdoc" {
					parsed.Audit.UnsafeAttrs = append(parsed.Audit.UnsafeAttrs, a.Name)
					parsed.Audit.Errors = append(parsed.Audit.Errors, fmt.Sprintf("Forbidden attribute %q on <%s> (%s)", a.Name, n.Tag, n.ID))
				}
				if lower == "href" || lower == "src" || lower == "action" || lower == "formaction" {
					valLower := strings.ToLower(strings.TrimSpace(a.Value))
					if strings.HasPrefix(valLower, "javascript:") || strings.HasPrefix(valLower, "vbscript:") || strings.HasPrefix(valLower, "data:") {
						parsed.Audit.UnsafeURLs = append(parsed.Audit.UnsafeURLs, a.Value)
						parsed.Audit.Errors = append(parsed.Audit.Errors, fmt.Sprintf("Unsafe URL scheme in %s on <%s> (%s)", a.Name, n.Tag, n.ID))
					}
					for _, seg := range SplitTextSegments(a.Value) {
						if seg.Kind == "binding" && seg.Name != "" && !bindingSeen[seg.Name] {
							bindingSeen[seg.Name] = true
							parsed.Audit.Bindings = append(parsed.Audit.Bindings, seg.Name)
						}
					}
				}
			}
			if semanticLandmarks[n.Tag] {
				parsed.Landmarks = append(parsed.Landmarks, TemplateNode{
					ID:      n.ID,
					Kind:    n.Kind,
					Tag:     n.Tag,
					Classes: n.Classes,
				})
			}
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(node)
	parsed.Audit.OK = len(parsed.Audit.Errors) == 0
}

// ValidateTemplateSource validates raw .grab.html source for zero-div, zero-inline-style,
// GRAB template parser safety, and optional preservation of existing {identifier} bindings.
func ValidateTemplateSource(name, source string, requiredBindings []string) (*ParsedTemplate, error) {
	parsed, err := ParseTemplateAST(source)
	if err != nil {
		return nil, err
	}
	if !parsed.Audit.OK {
		return parsed, fmt.Errorf("template semantic audit failed: %s", strings.Join(parsed.Audit.Errors, "; "))
	}
	if _, err := template.Parse(name, source); err != nil {
		return parsed, fmt.Errorf("GRAB template validation failed: %w", err)
	}
	if len(requiredBindings) > 0 {
		present := map[string]bool{}
		for _, b := range parsed.Audit.Bindings {
			present[b] = true
		}
		var missing []string
		for _, req := range requiredBindings {
			if !present[req] {
				missing = append(missing, "{"+req+"}")
			}
		}
		if len(missing) > 0 {
			return parsed, fmt.Errorf("protected template bindings cannot be removed: %s", strings.Join(missing, ", "))
		}
	}
	return parsed, nil
}

// SerializeTemplateAST renders a ParsedTemplate back into deterministic formatted .grab.html.
func SerializeTemplateAST(parsed *ParsedTemplate) string {
	if parsed == nil || parsed.Root == nil {
		return ""
	}
	var sb strings.Builder
	if parsed.HasDoctype {
		dt := parsed.Doctype
		if dt == "" {
			dt = "<!doctype html>"
		}
		sb.WriteString(dt)
		sb.WriteByte('\n')
	}
	for _, ch := range parsed.Root.Children {
		writeSerializedNode(&sb, ch, 0)
	}
	return sb.String()
}

func writeSerializedNode(sb *strings.Builder, node *TemplateNode, depth int) {
	if node == nil {
		return
	}
	indent := strings.Repeat("  ", depth)
	if node.Kind == "text" {
		sb.WriteString(indent)
		if len(node.Segments) > 0 {
			for _, seg := range node.Segments {
				if seg.Kind == "binding" {
					sb.WriteString("{" + seg.Name + "}")
				} else {
					sb.WriteString(escapePreservingBraces(seg.Text))
				}
			}
		} else {
			sb.WriteString(escapePreservingBraces(node.Text))
		}
		sb.WriteByte('\n')
		return
	}

	sb.WriteString(indent)
	sb.WriteByte('<')
	sb.WriteString(node.Tag)
	for _, a := range node.Attrs {
		if strings.EqualFold(a.Name, "style") {
			continue
		}
		val := a.Value
		if strings.EqualFold(a.Name, "class") && len(node.Classes) > 0 {
			val = strings.Join(node.Classes, " ")
		}
		sb.WriteByte(' ')
		sb.WriteString(a.Name)
		sb.WriteString(`="`)
		sb.WriteString(escapeAttrPreservingBraces(val))
		sb.WriteByte('"')
	}
	if !hasAttr(node.Attrs, "class") && len(node.Classes) > 0 {
		sb.WriteString(` class="`)
		sb.WriteString(html.EscapeString(strings.Join(node.Classes, " ")))
		sb.WriteByte('"')
	}
	sb.WriteByte('>')
	if voidHTMLTags[node.Tag] {
		sb.WriteByte('\n')
		return
	}
	if len(node.Children) == 1 && node.Children[0].Kind == "text" && !strings.Contains(node.Children[0].Text, "\n") {
		ch := node.Children[0]
		if len(ch.Segments) > 0 {
			for _, seg := range ch.Segments {
				if seg.Kind == "binding" {
					sb.WriteString("{" + seg.Name + "}")
				} else {
					sb.WriteString(escapePreservingBraces(seg.Text))
				}
			}
		} else {
			sb.WriteString(escapePreservingBraces(ch.Text))
		}
		sb.WriteString("</")
		sb.WriteString(node.Tag)
		sb.WriteString(">\n")
		return
	}
	sb.WriteByte('\n')
	for _, ch := range node.Children {
		writeSerializedNode(sb, ch, depth+1)
	}
	sb.WriteString(indent)
	sb.WriteString("</")
	sb.WriteString(node.Tag)
	sb.WriteString(">\n")
}

func hasAttr(attrs []TemplateAttr, name string) bool {
	for _, a := range attrs {
		if strings.EqualFold(a.Name, name) {
			return true
		}
	}
	return false
}

func escapePreservingBraces(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func escapeAttrPreservingBraces(s string) string {
	s = escapePreservingBraces(s)
	s = strings.ReplaceAll(s, `"`, "&#34;")
	return s
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func isTagNameChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-' || b == '_'
}
