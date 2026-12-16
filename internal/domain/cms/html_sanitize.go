package cms

import (
	"html/template"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// CMS page content and rich-text block bodies are merchant-written HTML.
// CleanHTML parses that HTML and rebuilds it from an allow-list: anything not
// listed below is removed, never passed through. Pattern-based removal cannot
// cover HTML's equivalent spellings (entities, unquoted values, nested or
// split tags, SVG/MathML), so the parser's tree is the only input trusted.

// allowedElements maps each kept element to its kept attributes (besides
// class, which every kept element may carry).
var allowedElements = map[string]map[string]bool{
	"p": nil, "br": nil, "hr": nil,
	"h1": {"id": true}, "h2": {"id": true}, "h3": {"id": true},
	"h4": {"id": true}, "h5": {"id": true}, "h6": {"id": true},
	"strong": nil, "b": nil, "em": nil, "i": nil, "u": nil, "s": nil,
	"sub": nil, "sup": nil, "small": nil, "mark": nil,
	"blockquote": nil, "ul": nil, "ol": nil, "li": nil, "dl": nil, "dt": nil, "dd": nil,
	"a":      {"href": true, "title": true, "target": true},
	"img":    {"src": true, "alt": true, "width": true, "height": true, "srcset": true, "sizes": true, "loading": true},
	"figure": nil, "figcaption": nil, "code": nil, "pre": nil,
	"table": nil, "caption": nil, "thead": nil, "tbody": nil, "tfoot": nil, "tr": nil,
	"th":  {"colspan": true, "rowspan": true, "scope": true},
	"td":  {"colspan": true, "rowspan": true},
	"div": nil, "span": nil,
}

// droppedWithContent are removed together with everything inside them: their
// content is code, embedded documents or form controls, not page text.
var droppedWithContent = map[string]bool{
	"script": true, "style": true, "template": true, "noscript": true,
	"iframe": true, "frame": true, "frameset": true, "object": true, "embed": true,
	"applet": true, "svg": true, "math": true, "textarea": true, "select": true,
	"option": true, "button": true, "input": true, "title": true, "head": true,
	"meta": true, "link": true, "base": true, "audio": true, "video": true,
	"source": true, "track": true, "canvas": true, "map": true, "area": true,
	"xmp": true, "plaintext": true, "noembed": true, "noframes": true,
}

var voidElements = map[string]bool{"br": true, "hr": true, "img": true}

// HeadingIDPrefix is put in front of heading ids so content cannot reuse an
// id the page or its scripts rely on.
const HeadingIDPrefix = "content-"

// CleanHTML returns raw rebuilt from allowed elements and attributes only.
// CleanHTML(CleanHTML(x)) == CleanHTML(x).
func CleanHTML(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	context := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(raw), context)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, n := range nodes {
		writeNode(&b, n)
	}
	return strings.TrimSpace(b.String())
}

// SanitizeHTML is CleanHTML for templates.
func SanitizeHTML(raw string) template.HTML {
	return template.HTML(CleanHTML(raw)) // #nosec G203 -- rebuilt from the allow-list above
}

func writeNode(b *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		b.WriteString(html.EscapeString(n.Data))
	case html.ElementNode:
		writeElement(b, n)
	}
	// Comments, doctypes and anything else are dropped.
}

func writeChildren(b *strings.Builder, n *html.Node) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeNode(b, c)
	}
}

func writeElement(b *strings.Builder, n *html.Node) {
	if n.Namespace != "" || droppedWithContent[n.Data] {
		return
	}
	attrs, ok := allowedElements[n.Data]
	if !ok {
		// Unknown or disallowed wrapper (font, form, section, …): keep its
		// content, drop the tag.
		writeChildren(b, n)
		return
	}
	b.WriteByte('<')
	b.WriteString(n.Data)
	blank := false
	for _, a := range n.Attr {
		if a.Namespace != "" {
			continue
		}
		key := strings.ToLower(a.Key)
		if key != "class" && !attrs[key] {
			continue
		}
		val, keep := cleanAttr(n.Data, key, a.Val)
		if !keep {
			continue
		}
		if key == "target" {
			blank = true
		}
		writeAttr(b, key, val)
	}
	if blank {
		writeAttr(b, "rel", "noopener noreferrer")
	}
	b.WriteByte('>')
	if voidElements[n.Data] {
		return
	}
	// The parser drops one newline right after <pre>; write it back so a
	// second pass keeps the content's own leading newline.
	if n.Data == "pre" && n.FirstChild != nil && n.FirstChild.Type == html.TextNode &&
		strings.HasPrefix(n.FirstChild.Data, "\n") {
		b.WriteByte('\n')
	}
	writeChildren(b, n)
	b.WriteString("</")
	b.WriteString(n.Data)
	b.WriteByte('>')
}

func writeAttr(b *strings.Builder, key, val string) {
	b.WriteByte(' ')
	b.WriteString(key)
	b.WriteString(`="`)
	b.WriteString(html.EscapeString(val))
	b.WriteByte('"')
}

// cleanAttr checks one allowed attribute's value. Values arrive entity-decoded
// from the parser.
func cleanAttr(element, key, val string) (string, bool) {
	switch key {
	case "class", "title", "alt", "sizes":
		return val, true
	case "href":
		return safeURL(val, linkSchemes)
	case "src":
		return safeURL(val, imageSchemes)
	case "srcset":
		return safeSrcset(val)
	case "target":
		return "_blank", strings.EqualFold(strings.TrimSpace(val), "_blank")
	case "width", "height", "colspan", "rowspan":
		v := strings.TrimSpace(val)
		return v, isDigits(v) && len(v) <= 5
	case "loading":
		v := strings.ToLower(strings.TrimSpace(val))
		return v, v == "lazy" || v == "eager"
	case "scope":
		v := strings.ToLower(strings.TrimSpace(val))
		return v, v == "row" || v == "col" || v == "rowgroup" || v == "colgroup"
	case "id":
		return headingID(val)
	}
	return "", false
}

var (
	linkSchemes  = map[string]bool{"http": true, "https": true, "mailto": true, "tel": true}
	imageSchemes = map[string]bool{"https": true}
)

// safeURL keeps relative URLs and absolute URLs with an allowed scheme.
// Browsers ignore ASCII tab and newline inside a URL and trim surrounding
// spaces and control characters, so the scheme is read after doing the same.
func safeURL(raw string, schemes map[string]bool) (string, bool) {
	v := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, raw)
	v = strings.TrimFunc(v, func(r rune) bool { return r <= ' ' })
	if v == "" {
		return "", false
	}
	for _, r := range v {
		if r < ' ' || r == 0x7f {
			return "", false
		}
	}
	end := strings.IndexAny(v, "/?#")
	head := v
	if end >= 0 {
		head = v[:end]
	}
	if i := strings.IndexByte(head, ':'); i >= 0 {
		if !schemes[strings.ToLower(head[:i])] {
			return "", false
		}
	}
	return v, true
}

// safeSrcset keeps a srcset only when every candidate URL is safe.
func safeSrcset(raw string) (string, bool) {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		fields := strings.Fields(p)
		if len(fields) == 0 || len(fields) > 2 {
			return "", false
		}
		u, ok := safeURL(fields[0], imageSchemes)
		if !ok {
			return "", false
		}
		if len(fields) == 2 {
			if !isDescriptor(fields[1]) {
				return "", false
			}
			u += " " + fields[1]
		}
		out = append(out, u)
	}
	return strings.Join(out, ", "), len(out) > 0
}

// headingID keeps letters, digits, '-' and '_' and adds HeadingIDPrefix once.
func headingID(raw string) (string, bool) {
	v := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		}
		return -1
	}, raw)
	if v == "" {
		return "", false
	}
	if !strings.HasPrefix(v, HeadingIDPrefix) {
		v = HeadingIDPrefix + v
	}
	return v, true
}

// isDescriptor accepts a srcset width or density descriptor: 300w, 1.5x.
func isDescriptor(s string) bool {
	if len(s) < 2 || (s[len(s)-1] != 'w' && s[len(s)-1] != 'x') {
		return false
	}
	for _, r := range s[:len(s)-1] {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
