package media

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
)

// SVG uploads (PR-1962b). An SVG is XML that can carry scripts, event
// handlers, external references and embedded HTML, so the library keeps
// only a copy rebuilt from an allow-list of elements and attributes. The
// original bytes are never stored.

const (
	// MaxSVGBytes is the largest SVG accepted for upload.
	MaxSVGBytes = 1 << 20
	// svgMaxDepth bounds element nesting.
	svgMaxDepth = 64

	svgNamespace = "http://www.w3.org/2000/svg"
	xlinkNS      = "http://www.w3.org/1999/xlink"
	xmlNS        = "http://www.w3.org/XML/1998/namespace"
)

// errNotSVG means the document parsed far enough to show its root is not
// <svg>: the upload is then an unsupported type, not a broken SVG.
var errNotSVG = errors.New("not an svg document")

// svgElements are the elements kept. Any other element is removed with
// everything inside it, except svgUnwrapped.
var svgElements = map[string]bool{
	"svg": true, "g": true, "path": true, "rect": true, "circle": true, "ellipse": true,
	"line": true, "polyline": true, "polygon": true, "text": true, "tspan": true,
	"defs": true, "linearGradient": true, "radialGradient": true, "stop": true,
	"clipPath": true, "mask": true, "pattern": true, "symbol": true, "use": true,
	"title": true, "desc": true, "marker": true,
	// Filters (common in design tool exports); feImage is not kept.
	"filter": true, "feGaussianBlur": true, "feOffset": true, "feBlend": true,
	"feColorMatrix": true, "feComposite": true, "feFlood": true, "feMerge": true,
	"feMergeNode": true, "feMorphology": true, "feComponentTransfer": true,
	"feFuncR": true, "feFuncG": true, "feFuncB": true, "feFuncA": true,
	"feDropShadow": true,
}

// svgUnwrapped elements are dropped but their children kept: a link or a
// switch around a drawing should not lose the drawing.
var svgUnwrapped = map[string]bool{"a": true, "switch": true}

// svgDrawable elements make a file worth keeping.
var svgDrawable = map[string]bool{
	"path": true, "rect": true, "circle": true, "ellipse": true, "line": true,
	"polyline": true, "polygon": true, "text": true, "tspan": true, "use": true,
}

// svgTextElements keep their character data.
var svgTextElements = map[string]bool{"text": true, "tspan": true, "title": true, "desc": true}

// svgAttributes are the attributes kept (no namespace). href is checked
// separately; style is filtered.
var svgAttributes = map[string]bool{}

func init() {
	for _, a := range strings.Fields(`id class x y width height viewBox preserveAspectRatio version
		d points cx cy r rx ry x1 y1 x2 y2 fx fy fr pathLength transform
		fill fill-opacity fill-rule stroke stroke-width stroke-linecap stroke-linejoin
		stroke-miterlimit stroke-dasharray stroke-dashoffset stroke-opacity opacity color
		display visibility overflow clip-path clip-rule mask filter isolation mix-blend-mode
		font-family font-size font-weight font-style font-variant text-anchor
		dominant-baseline alignment-baseline baseline-shift letter-spacing word-spacing
		text-decoration writing-mode dx dy rotate textLength lengthAdjust
		gradientUnits gradientTransform spreadMethod offset stop-color stop-opacity
		patternUnits patternContentUnits patternTransform clipPathUnits maskUnits maskContentUnits
		marker-start marker-mid marker-end refX refY markerWidth markerHeight markerUnits orient
		filterUnits primitiveUnits stdDeviation in in2 result mode operator k1 k2 k3 k4
		values type tableValues slope intercept amplitude exponent offset
		flood-color flood-opacity radius color-interpolation-filters
		shape-rendering text-rendering image-rendering vector-effect paint-order`) {
		svgAttributes[a] = true
	}
}

// svgResult is a sanitised SVG.
type svgResult struct {
	Data    []byte
	Removed int // elements and attributes left out
	Width   int // from viewBox, else width/height; 0 when unknown
	Height  int
}

// sanitizeSVG rebuilds data from the allow-list. It refuses a DTD or
// entity declaration, a document that is not well-formed UTF-8 XML, and
// one with nothing drawable left. errNotSVG reports a root other than
// <svg>.
func sanitizeSVG(data []byte) (svgResult, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // a UTF-8 byte order mark
	d := xml.NewDecoder(bytes.NewReader(data))            // strict by default
	var out bytes.Buffer
	res := svgResult{}
	type frame struct {
		name  string
		kept  bool // the element was written
		skip  bool // inside a removed element
		text  bool // character data is kept
		local string
	}
	var stack []frame
	drawable := false
	rootSeen := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if !rootSeen && strings.Contains(err.Error(), "CharsetReader") {
				return svgResult{}, svgError("SVG files must be UTF-8")
			}
			if !rootSeen {
				return svgResult{}, errNotSVG
			}
			return svgResult{}, svgError("the SVG is not well-formed XML")
		}
		switch t := tok.(type) {
		case xml.Directive:
			return svgResult{}, svgError("SVG files with a DOCTYPE or entities are not accepted")
		case xml.ProcInst:
			if t.Target != "xml" {
				res.Removed++
			}
		case xml.Comment:
			// dropped
		case xml.StartElement:
			if !rootSeen {
				if t.Name.Local != "svg" || (t.Name.Space != "" && t.Name.Space != svgNamespace) {
					return svgResult{}, errNotSVG
				}
				rootSeen = true
			} else if len(stack) == 0 {
				return svgResult{}, svgError("the SVG has more than one root element")
			}
			if len(stack) >= svgMaxDepth {
				return svgResult{}, svgError("the SVG is nested too deeply")
			}
			parent := frame{}
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			f := frame{local: t.Name.Local}
			inSVG := t.Name.Space == "" || t.Name.Space == svgNamespace
			switch {
			case parent.skip:
				f.skip = true
			case inSVG && svgElements[t.Name.Local]:
				f.kept = true
				f.text = svgTextElements[t.Name.Local]
				if svgDrawable[t.Name.Local] {
					drawable = true
				}
				writeSVGStart(&out, t, len(stack) == 0, &res)
			case inSVG && svgUnwrapped[t.Name.Local]:
				res.Removed++
				f.text = parent.text
			default:
				res.Removed++
				f.skip = true
			}
			stack = append(stack, f)
		case xml.EndElement:
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if f.kept {
				out.WriteString("</" + f.local + ">")
			}
		case xml.CharData:
			if !rootSeen && len(bytes.TrimSpace(t)) > 0 {
				return svgResult{}, errNotSVG
			}
			if len(stack) == 0 {
				continue
			}
			f := stack[len(stack)-1]
			if !f.text { // false in removed elements too
				continue
			}
			_ = xml.EscapeText(&out, t)
		}
	}
	if !rootSeen {
		return svgResult{}, errNotSVG
	}
	if !drawable {
		return svgResult{}, svgError("the SVG has nothing to show after unsafe parts were removed")
	}
	res.Data = out.Bytes()
	return res, nil
}

// svgError is a refused upload.
type svgError string

func (e svgError) Error() string { return string(e) }

// writeSVGStart writes a kept element with its allowed attributes. The
// root also gets the SVG namespace and its size.
func writeSVGStart(out *bytes.Buffer, t xml.StartElement, root bool, res *svgResult) {
	out.WriteString("<" + t.Name.Local)
	if root {
		out.WriteString(` xmlns="` + svgNamespace + `"`)
	}
	seen := map[string]bool{}
	var width, height, viewBox string
	for _, a := range t.Attr {
		if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
			continue // namespace declarations are rewritten, not counted
		}
		name, value, ok := svgAttribute(a)
		if !ok || seen[name] {
			res.Removed++
			continue
		}
		seen[name] = true
		if root {
			switch name {
			case "width":
				width = value
			case "height":
				height = value
			case "viewBox":
				viewBox = value
			}
		}
		out.WriteString(" " + name + `="`)
		_ = xml.EscapeText(out, []byte(value))
		out.WriteString(`"`)
	}
	out.WriteString(">")
	if root {
		res.Width, res.Height = svgSize(viewBox, width, height)
	}
}

// svgAttribute is the name an attribute is written under and its value,
// or ok false when it is left out.
func svgAttribute(a xml.Attr) (string, string, bool) {
	name := a.Name.Local
	switch a.Name.Space {
	case "":
	case xlinkNS:
		if name != "href" {
			return "", "", false
		}
	case xmlNS:
		if name == "space" {
			return "xml:space", a.Value, a.Value == "default" || a.Value == "preserve"
		}
		return "", "", false
	default:
		return "", "", false
	}
	value := a.Value
	if name == "href" {
		v := strings.TrimSpace(value)
		if !strings.HasPrefix(v, "#") || len(v) < 2 || strings.ContainsAny(v, " \t\r\n()<>\"'") {
			return "", "", false
		}
		return "href", v, true
	}
	if name == "style" {
		return "style", value, safeSVGStyle(value)
	}
	if !svgAttributes[name] {
		return "", "", false
	}
	return name, value, onlyLocalURLs(value)
}

// onlyLocalURLs reports whether every url(…) in v points inside the file.
func onlyLocalURLs(v string) bool {
	low := strings.ToLower(v)
	for {
		i := strings.Index(low, "url(")
		if i < 0 {
			return true
		}
		rest := strings.TrimLeft(low[i+4:], " \t\r\n'\"")
		if !strings.HasPrefix(rest, "#") {
			return false
		}
		low = rest
	}
}

// safeSVGStyle keeps an inline style without escapes, at-rules,
// expressions or external url(…).
func safeSVGStyle(v string) bool {
	low := strings.ToLower(v)
	// Script URLs and bindings (-moz-binding, behavior) need url(…), which
	// onlyLocalURLs limits to #fragments.
	if strings.ContainsAny(low, `\@<>`) || strings.Contains(low, "expression") {
		return false
	}
	return onlyLocalURLs(low)
}

// svgSize reads the pixel size from viewBox, else from plain width and
// height (numbers, optionally px).
func svgSize(viewBox, width, height string) (int, int) {
	f := strings.FieldsFunc(viewBox, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' || r == '\n' || r == '\r' })
	if len(f) == 4 {
		w, errW := strconv.ParseFloat(f[2], 64)
		h, errH := strconv.ParseFloat(f[3], 64)
		if errW == nil && errH == nil && w > 0 && h > 0 && w < 1e6 && h < 1e6 {
			return int(math.Round(w)), int(math.Round(h))
		}
	}
	w, h := svgLength(width), svgLength(height)
	if w > 0 && h > 0 {
		return w, h
	}
	return 0, 0
}

func svgLength(v string) int {
	v = strings.TrimSuffix(strings.TrimSpace(v), "px")
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n <= 0 || n >= 1e6 {
		return 0
	}
	return int(math.Round(n))
}
