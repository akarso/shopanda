package media

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

const svgHead = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`

func TestSanitizeSVG_Table(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    string // exact output; "" to skip
		removed int
		absent  []string
		err     string // substring of a refusal; "-" for errNotSVG
	}{
		{
			name: "a plain icon is kept",
			in:   `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M0 0h24v24H0z" fill="#f00"/></svg>`,
			want: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M0 0h24v24H0z" fill="#f00"></path></svg>`,
		},
		{
			name:    "script and its text are removed",
			in:      svgHead + `<script>alert(1)</script><rect width="1" height="1"/></svg>`,
			want:    svgHead + `<rect width="1" height="1"></rect></svg>`,
			removed: 1,
		},
		{
			name:    "foreignObject and embedded HTML are removed",
			in:      svgHead + `<foreignObject><body xmlns="http://www.w3.org/1999/xhtml"><iframe src="x"/></body></foreignObject><circle r="2"/></svg>`,
			want:    svgHead + `<circle r="2"></circle></svg>`,
			removed: 1,
		},
		{
			name:    "event handlers are removed",
			in:      `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><path d="M0 0" onclick="x()" OnMouseOver="y()"/></svg>`,
			want:    `<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0"></path></svg>`,
			removed: 3,
		},
		{
			name: "external and javascript hrefs are removed, local ones kept as href",
			in: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><defs><path id="p" d="M0 0"/></defs>` +
				`<use xlink:href="#p"/><use href="https://evil.example/x.svg#p"/><use xlink:href="javascript:alert(1)"/><use href=" #p "/><use href="#"/><use href="#p) url(x"/></svg>`,
			want: `<svg xmlns="http://www.w3.org/2000/svg"><defs><path id="p" d="M0 0"></path></defs>` +
				`<use href="#p"></use><use></use><use></use><use href="#p"></use><use></use><use></use></svg>`,
			removed: 4,
		},
		{
			name:    "a link around a drawing keeps the drawing",
			in:      svgHead + `<a href="https://evil.example"><path d="M1 1"/></a></svg>`,
			want:    svgHead + `<path d="M1 1"></path></svg>`,
			removed: 1,
		},
		{
			name:    "image, style elements and animation are removed",
			in:      svgHead + `<image href="https://x/y.png"/><style>@import url(https://x);</style><rect><set attributeName="href" to="javascript:1"/><animate attributeName="fill"/></rect></svg>`,
			want:    svgHead + `<rect></rect></svg>`,
			removed: 4,
		},
		{
			name:    "external url() in presentation attributes is removed, local kept",
			in:      svgHead + `<rect fill="url(#g)" stroke="url( 'https://x/#g')" filter="URL(javascript:x)" mask="url(&quot;#m&quot;)"/></svg>`,
			want:    svgHead + `<rect fill="url(#g)" mask="url(&#34;#m&#34;)"></rect></svg>`,
			removed: 2,
		},
		{
			name:    "unsafe inline styles are removed, plain ones kept",
			in:      svgHead + `<rect style="fill:red;stroke:#000"/><rect style="fill:url(https://x)"/><rect style="background:expression(alert(1))"/><rect style="fill:\72 ed"/><rect style="@import x"/><rect style="fill:url(#g)"/></svg>`,
			want:    svgHead + `<rect style="fill:red;stroke:#000"></rect><rect></rect><rect></rect><rect></rect><rect></rect><rect style="fill:url(#g)"></rect></svg>`,
			removed: 4,
		},
		{
			name:    "editor metadata and foreign attributes are removed",
			in:      `<svg xmlns="http://www.w3.org/2000/svg" xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" xmlns:sodipodi="http://sodipodi.sourceforge.net/DTD/sodipodi-0.dtd" inkscape:version="1.3"><sodipodi:namedview id="n"/><metadata><x/></metadata><g inkscape:label="Layer 1"><path d="M0 0"/></g></svg>`,
			want:    `<svg xmlns="http://www.w3.org/2000/svg"><g><path d="M0 0"></path></g></svg>`,
			removed: 4,
		},
		{
			name: "text is kept and escaped, comments dropped",
			in:   svgHead + `<!-- hi --><title>Logo &amp; co</title><text x="1">A&lt;b<tspan>c</tspan><![CDATA[<i>]]></text></svg>`,
			want: svgHead + `<title>Logo &amp; co</title><text x="1">A&lt;b<tspan>c</tspan>&lt;i&gt;</text></svg>`,
		},
		{
			name:    "a stylesheet instruction is removed",
			in:      `<?xml version="1.0"?><?xml-stylesheet href="https://x/a.css"?>` + svgHead + `<path d="M0 0"/></svg>`,
			want:    svgHead + `<path d="M0 0"></path></svg>`,
			removed: 1,
		},
		{
			name:    "a prefixed SVG namespace and xml:space",
			in:      `<s:svg xmlns:s="http://www.w3.org/2000/svg" xml:space="preserve" xml:lang="en"><s:path d="M0 0"/></s:svg>`,
			want:    `<svg xmlns="http://www.w3.org/2000/svg" xml:space="preserve"><path d="M0 0"></path></svg>`,
			removed: 1,
		},
		{
			name: "an svg without a namespace gets one",
			in:   `<svg viewBox="0 0 1 1"><rect/></svg>`,
			want: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect></rect></svg>`,
		},
		{
			name:    "elements in another namespace are removed",
			in:      `<svg xmlns="http://www.w3.org/2000/svg" xmlns:h="http://www.w3.org/1999/xhtml"><h:script>x</h:script><h:path d="M0 0"/><path d="M0 0"/></svg>`,
			want:    `<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0"></path></svg>`,
			removed: 2,
		},
		{
			name:    "text outside text elements is dropped",
			in:      svgHead + `<g>stray<a>also<path d="M0 0"/></a></g><text>kept<a>linked</a></text></svg>`,
			want:    svgHead + `<g><path d="M0 0"></path></g><text>keptlinked</text></svg>`,
			removed: 2,
		},
		{
			name: "href once; other xlink attributes and odd xml:space removed",
			in: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" xml:space="x">` +
				`<use href="#a" xlink:href="#b" xlink:fill="red" xlink:x="1"/></svg>`,
			want:    `<svg xmlns="http://www.w3.org/2000/svg"><use href="#a"></use></svg>`,
			removed: 4,
		},
		{
			name: "a use alone is drawable",
			in:   svgHead + `<use href="#x"/></svg>`,
			want: svgHead + `<use href="#x"></use></svg>`,
		},
		{name: "a second root is refused", in: svgHead + `<path/></svg><svg><script>x</script></svg>`, err: "more than one root"},
		{name: "garbage before the root is not an SVG", in: `<?xml version="1.0"?><1x/>`, err: "-"},
		{name: "a DOCTYPE is refused", in: `<?xml version="1.0"?><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">` + svgHead + `<path/></svg>`, err: "DOCTYPE"},
		{name: "entities are refused", in: `<!DOCTYPE svg [<!ENTITY a "aaaa"><!ENTITY b "&a;&a;">]>` + svgHead + `<text>&b;</text></svg>`, err: "DOCTYPE"},
		{name: "an undeclared entity is refused", in: svgHead + `<text>&xxe;</text></svg>`, err: "well-formed"},
		{name: "nothing drawable left is refused", in: svgHead + `<script>x</script><image href="x"/></svg>`, err: "nothing to show"},
		{name: "drawables only inside removed parts are refused", in: svgHead + `<foreignObject><path d="M0 0"/></foreignObject></svg>`, err: "nothing to show"},
		{name: "broken XML after the root is refused", in: svgHead + `<path></svg>`, err: "well-formed"},
		{name: "not UTF-8 is refused", in: `<?xml version="1.0" encoding="ISO-8859-1"?>` + svgHead + `<path/></svg>`, err: "UTF-8"},
		{name: "deep nesting is refused", in: svgHead + strings.Repeat("<g>", 70) + `<path/>` + strings.Repeat("</g>", 70) + `</svg>`, err: "nested too deeply"},
		{name: "HTML is not an SVG", in: `<!-- x --><html><body><svg><path/></svg></body></html>`, err: "-"},
		{name: "another XML root is not an SVG", in: `<?xml version="1.0"?><feed><svg/></feed>`, err: "-"},
		{name: "an svg in another namespace is not an SVG", in: `<svg xmlns="http://example.com/x"><path/></svg>`, err: "-"},
		{name: "plain text is not an SVG", in: `hello <svg>`, err: "-"},
		{name: "empty is not an SVG", in: ``, err: "-"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := sanitizeSVG([]byte(c.in))
			switch {
			case c.err == "-":
				if !errors.Is(err, errNotSVG) {
					t.Fatalf("err = %v, want errNotSVG", err)
				}
				return
			case c.err != "":
				if err == nil || errors.Is(err, errNotSVG) || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			case err != nil:
				t.Fatalf("err = %v", err)
			}
			if c.want != "" && string(res.Data) != c.want {
				t.Fatalf("out =\n%s\nwant\n%s", res.Data, c.want)
			}
			if res.Removed != c.removed {
				t.Fatalf("removed = %d, want %d", res.Removed, c.removed)
			}
		})
	}
}

func TestSanitizeSVG_Size(t *testing.T) {
	for _, c := range []struct {
		in   string
		w, h int
	}{
		{`<svg viewBox="0 0 24.4 12.6" width="100" height="50"><path/></svg>`, 24, 13},
		{`<svg viewBox="0,0,30,40"><path/></svg>`, 30, 40},
		{`<svg viewBox="0 0 0 10" width="100px" height="50"><path/></svg>`, 100, 50},
		{`<svg viewBox="bad" width="100" height="50"><path/></svg>`, 100, 50},
		{`<svg viewBox="0 0 30" width="7" height="8"><path/></svg>`, 7, 8},
		{`<svg viewBox="0 0 30 40 50" width="7" height="8"><path/></svg>`, 7, 8},
		{`<svg width="100%" height="50"><path/></svg>`, 0, 0},
		{`<svg width="2000000" height="5"><path/></svg>`, 0, 0},
		{`<svg viewBox="0 0 2000000 5"><path/></svg>`, 0, 0},
		{`<svg><path/></svg>`, 0, 0},
		{`<svg><g viewBox="0 0 5 5"/><path/></svg>`, 0, 0},
	} {
		res, err := sanitizeSVG([]byte(c.in))
		if err != nil || res.Width != c.w || res.Height != c.h {
			t.Errorf("%s: %dx%d %v, want %dx%d", c.in, res.Width, res.Height, err, c.w, c.h)
		}
	}
}

// Real exports: their drawing survives, editor extras do not.
func TestSanitizeSVG_ToolExports(t *testing.T) {
	inkscape := `<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<!-- Created with Inkscape (http://www.inkscape.org/) -->
<svg width="210mm" height="297mm" viewBox="0 0 210 297" version="1.1" id="svg1" inkscape:version="1.3 (0e150ed6c4, 2023-07-21)" sodipodi:docname="logo.svg"
   xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" xmlns:sodipodi="http://sodipodi.sourceforge.net/DTD/sodipodi-0.dtd"
   xmlns="http://www.w3.org/2000/svg" xmlns:svg="http://www.w3.org/2000/svg">
  <sodipodi:namedview id="namedview1" pagecolor="#ffffff" inkscape:zoom="0.5"/>
  <defs id="defs1"><linearGradient id="g1" inkscape:collect="always"><stop style="stop-color:#000000;stop-opacity:1;" offset="0"/></linearGradient></defs>
  <g inkscape:label="Layer 1" inkscape:groupmode="layer" id="layer1">
    <rect style="fill:url(#g1);stroke-width:0.26" id="rect1" width="100" height="50" x="10" y="10"/>
  </g>
</svg>`
	illustrator := `<?xml version="1.0" encoding="utf-8"?>
<!-- Generator: Adobe Illustrator 27.0.0, SVG Export Plug-In . SVG Version: 6.00 Build 0)  -->
<svg version="1.1" id="Layer_1" xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" x="0px" y="0px"
	 viewBox="0 0 200 100" style="enable-background:new 0 0 200 100;" xml:space="preserve">
<g><polygon fill="#E30613" points="0,0 200,0 100,100"/><circle cx="100" cy="50" r="20"/></g>
</svg>`
	figma := `<svg width="48" height="48" viewBox="0 0 48 48" fill="none" xmlns="http://www.w3.org/2000/svg">
<g clip-path="url(#clip0_1_2)"><path fill-rule="evenodd" clip-rule="evenodd" d="M24 0L48 48H0L24 0Z" fill="#1E1E1E"/></g>
<defs><clipPath id="clip0_1_2"><rect width="48" height="48" fill="white"/></clipPath></defs>
</svg>`
	for name, c := range map[string]struct {
		in     string
		keep   []string
		w, h   int
		remove int
	}{
		"inkscape":    {inkscape, []string{`<rect style="fill:url(#g1);stroke-width:0.26" id="rect1" width="100" height="50" x="10" y="10">`, `<stop style="stop-color:#000000;stop-opacity:1;" offset="0">`}, 210, 297, 6},
		"illustrator": {illustrator, []string{`<polygon fill="#E30613" points="0,0 200,0 100,100">`, `xml:space="preserve"`, `style="enable-background:new 0 0 200 100;"`}, 200, 100, 0},
		"figma":       {figma, []string{`<g clip-path="url(#clip0_1_2)">`, `<clipPath id="clip0_1_2">`}, 48, 48, 0},
	} {
		res, err := sanitizeSVG([]byte(c.in))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, k := range c.keep {
			if !strings.Contains(string(res.Data), k) {
				t.Errorf("%s: %q missing from\n%s", name, k, res.Data)
			}
		}
		if strings.Contains(string(res.Data), "inkscape") || strings.Contains(string(res.Data), "sodipodi") {
			t.Errorf("%s: editor data kept:\n%s", name, res.Data)
		}
		if res.Width != c.w || res.Height != c.h || res.Removed != c.remove {
			t.Errorf("%s: %dx%d removed %d, want %dx%d removed %d", name, res.Width, res.Height, res.Removed, c.w, c.h, c.remove)
		}
		if _, err := sanitizeSVG(res.Data); err != nil {
			t.Errorf("%s: the output does not sanitise again: %v", name, err)
		}
	}
}

// FuzzSanitizeSVG: whatever goes in, the output is well-formed XML made
// only of allowed elements and attributes, with no handler, no script URL
// and no external reference, and cleaning it again changes nothing.
func FuzzSanitizeSVG(f *testing.F) {
	for _, s := range []string{
		svgHead + `<path d="M0 0" onload="x"/></svg>`,
		svgHead + `<script>x</script><use href="#a"/><use href="http://x"/></svg>`,
		svgHead + `<a><text>t<tspan style="fill:url(http://x)">u</tspan></text></a></svg>`,
		`<svg xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="javascript:1"/><rect fill="url(#a)"/></svg>`,
		`<svg><foreignObject><path/></foreignObject><g><circle/></g></svg>`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		res, err := sanitizeSVG(in)
		if err != nil {
			return
		}
		checkSanitizedSVG(t, res.Data)
		again, err := sanitizeSVG(res.Data)
		if err != nil || !bytes.Equal(again.Data, res.Data) || again.Removed != 0 {
			t.Fatalf("not stable: %v\n%s\n%s", err, res.Data, again.Data)
		}
	})
}

func checkSanitizedSVG(t *testing.T, out []byte) {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(out))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("output is not XML: %v\n%s", err, out)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			if !svgElements[e.Name.Local] || e.Name.Space != svgNamespace {
				t.Fatalf("element %v kept:\n%s", e.Name, out)
			}
			for _, a := range e.Attr {
				n := a.Name.Local
				low := strings.ToLower(a.Value)
				switch {
				case a.Name.Space == "" && n == "xmlns":
				case a.Name.Space == xmlNS && n == "space":
				case a.Name.Space != "":
					t.Fatalf("attribute %v kept:\n%s", a.Name, out)
				case n == "href":
					if !strings.HasPrefix(a.Value, "#") {
						t.Fatalf("href %q kept", a.Value)
					}
				case n != "style" && !svgAttributes[n]:
					t.Fatalf("attribute %q kept", n)
				}
				// Only href and url(…) load anything; both must stay inside the file.
				if strings.HasPrefix(strings.ToLower(n), "on") || ((n == "href" || n == "style") && strings.Contains(low, "javascript:")) || !onlyLocalURLs(low) {
					t.Fatalf("unsafe attribute %s=%q kept", n, a.Value)
				}
			}
		case xml.ProcInst, xml.Directive:
			t.Fatalf("%T kept:\n%s", e, out)
		}
	}
}

// capturingStorage keeps what was saved.
type capturingStorage struct {
	mockStorage
	data map[string][]byte
}

func (c *capturingStorage) Save(path string, r io.Reader) error {
	b, _ := io.ReadAll(r)
	if c.data == nil {
		c.data = map[string][]byte{}
	}
	c.data[path] = b
	return c.mockStorage.Save(path, bytes.NewReader(b))
}

func TestUpload_SVG(t *testing.T) {
	storage := &capturingStorage{mockStorage: mockStorage{name: "test"}}
	repo := &mockAssetRepo{}
	svc := NewService(storage, repo, event.NewBus(mockLogger{}), mockLogger{})
	svc.SetImageProcessor(&mockProcessor{}, nil)
	in := `<?xml version="1.0"?>` + `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 20" onload="alert(1)"><script>x</script><path d="M0 0"/></svg>`
	for _, name := range []string{"logo.svg", "logo.png", "logo"} {
		res, err := svc.Upload(context.Background(), UploadInput{Filename: name, File: strings.NewReader(in)})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		a := res.Asset
		if a.MimeType != "image/svg+xml" || a.Filename != "logo.svg" || !strings.HasSuffix(a.Path, "/logo.svg") {
			t.Fatalf("%s: stored %q %q %q", name, a.MimeType, a.Filename, a.Path)
		}
		want := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 20"><path d="M0 0"></path></svg>`
		if string(storage.data[a.Path]) != want || a.Size != int64(len(want)) {
			t.Fatalf("%s: stored %q (%d)", name, storage.data[a.Path], a.Size)
		}
		if !res.Sanitized || res.SVGRemoved != 2 || len(res.Thumbnails) != 0 || len(a.Thumbnails) != 0 {
			t.Fatalf("%s: result %+v", name, res)
		}
		if a.Meta[MetaWidth] != 40 || a.Meta[MetaHeight] != 20 {
			t.Fatalf("%s: meta %v", name, a.Meta)
		}
	}
	// Starting with <svg (sniffed as text) or a comment (sniffed as HTML).
	for _, in := range []string{svgHead + `<path/></svg>`, "\uFEFF" + svgHead + `<path/></svg>`, `<!-- x -->` + svgHead + `<path/></svg>`} {
		res, err := svc.Upload(context.Background(), UploadInput{Filename: "i.svg", File: strings.NewReader(in)})
		if err != nil || res.Asset.MimeType != "image/svg+xml" || res.Asset.Meta[MetaWidth] != 24 {
			t.Fatalf("%q: %+v %v", in, res, err)
		}
	}
	res, err := svc.Upload(context.Background(), UploadInput{Filename: "n.svg", File: strings.NewReader(`<svg><path/></svg>`)})
	if _, has := res.Asset.Meta[MetaWidth]; err != nil || has {
		t.Fatalf("no size, no meta: %+v %v", res, err)
	}
	png := &capturingStorage{mockStorage: mockStorage{name: "test"}}
	plain := NewService(png, &mockAssetRepo{}, event.NewBus(mockLogger{}), mockLogger{})
	if res, err := plain.Upload(context.Background(), UploadInput{Filename: "x.png", File: bytes.NewReader(icoHeader)}); err != nil || res.Sanitized {
		t.Fatalf("not an SVG: %+v %v", res, err)
	}
}

func TestUpload_SVGRefused(t *testing.T) {
	for _, c := range []struct {
		name, filename, in, msg string
		private                 bool
	}{
		{"script only", "a.svg", svgHead + `<script>x</script></svg>`, "nothing to show", false},
		{"DOCTYPE", "a.svg", `<!DOCTYPE svg>` + svgHead + `<path/></svg>`, "DOCTYPE", false},
		{"HTML named .svg", "a.svg", `<html><body>hi</body></html>`, "unsupported file type: text/html", false},
		{"text", "a.txt", `just text`, "unsupported file type: text/plain", false},
		{"PNG named .svg", "a.svg", string(pngHeader()), "named .svg but is not an SVG", false},
		{"ICO named .SVGZ", "a.SVGZ", string(icoHeader), "named .svgz but is not an SVG", false},
		{"too big", "a.svg", svgHead + `<path d="` + strings.Repeat("M0 0", MaxSVGBytes/4) + `"/></svg>`, "at most 1048576 bytes", false},
		{"private download", "a.svg", svgHead + `<path/></svg>`, "unsupported file type", true},
	} {
		storage := &capturingStorage{mockStorage: mockStorage{name: "test"}}
		svc := NewService(storage, &mockAssetRepo{}, event.NewBus(mockLogger{}), mockLogger{})
		_, err := svc.Upload(context.Background(), UploadInput{Filename: c.filename, File: strings.NewReader(c.in), PrivateDownload: c.private})
		if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), c.msg) {
			t.Errorf("%s: %v, want %q", c.name, err, c.msg)
		}
		if len(storage.data) != 0 {
			t.Errorf("%s: saved %v", c.name, storage.data)
		}
	}
}

func pngHeader() []byte {
	return append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...)
}
