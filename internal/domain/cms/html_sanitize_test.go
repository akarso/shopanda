package cms_test

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/akarso/shopanda/internal/domain/cms"
)

// allowedForTest mirrors the documented allow-list (RUNBOOK "CMS HTML").
// Kept separate from the implementation on purpose: a change to one without
// the other fails the property checks below.
var allowedForTest = map[string]map[string]bool{
	"p": {}, "br": {}, "hr": {}, "h1": {"id": true}, "h2": {"id": true}, "h3": {"id": true},
	"h4": {"id": true}, "h5": {"id": true}, "h6": {"id": true},
	"strong": {}, "b": {}, "em": {}, "i": {}, "u": {}, "s": {}, "sub": {}, "sup": {},
	"small": {}, "mark": {}, "blockquote": {}, "ul": {}, "ol": {}, "li": {},
	"dl": {}, "dt": {}, "dd": {},
	"a":      {"href": true, "title": true, "target": true, "rel": true},
	"img":    {"src": true, "alt": true, "width": true, "height": true, "srcset": true, "sizes": true, "loading": true},
	"figure": {}, "figcaption": {}, "code": {}, "pre": {},
	"table": {}, "caption": {}, "thead": {}, "tbody": {}, "tfoot": {}, "tr": {},
	"th": {"colspan": true, "rowspan": true, "scope": true}, "td": {"colspan": true, "rowspan": true},
	"div": {}, "span": {},
}

// assertOnlyAllowed parses out and fails on any element or attribute outside
// the allow-list, or any URL attribute with a scheme other than the allowed ones.
func assertOnlyAllowed(t *testing.T, in, out string) {
	t.Helper()
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(out), body)
	if err != nil {
		t.Fatalf("output does not parse: %v\nin:  %q\nout: %q", err, in, out)
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.CommentNode, html.DoctypeNode:
			t.Errorf("comment or doctype kept\nin:  %q\nout: %q", in, out)
		case html.ElementNode:
			attrs, ok := allowedForTest[n.Data]
			if !ok {
				t.Errorf("element <%s> kept\nin:  %q\nout: %q", n.Data, in, out)
			}
			for _, a := range n.Attr {
				if a.Namespace != "" || (a.Key != "class" && !attrs[a.Key]) {
					t.Errorf("attribute %s on <%s> kept\nin:  %q\nout: %q", a.Key, n.Data, in, out)
				}
				if a.Key == "href" || a.Key == "src" || a.Key == "srcset" {
					v := strings.ToLower(strings.Join(strings.Fields(a.Val), ""))
					for _, bad := range []string{"javascript:", "vbscript:", "data:", "file:"} {
						if strings.Contains(v, bad) {
							t.Errorf("unsafe URL %q in %s\nin:  %q\nout: %q", a.Val, a.Key, in, out)
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
}

func TestCleanHTML_RemovesUnsafeMarkup(t *testing.T) {
	cases := []string{
		`<p>Hello</p><script>alert(1)</script>`,
		`<a href=javascript:alert(1)>x</a>`,
		`<a href="&#106;avascript:alert(1)">x</a>`,
		`<a href="java&#x09;script:alert(1)">x</a>`,
		`<a href=" JaVaScRiPt:alert(1)">x</a>`,
		`<a href="vbscript:msgbox(1)">x</a>`,
		`<a href="data:text/html,<script>alert(1)</script>">x</a>`,
		`<img src=x onerror=alert(1)>`,
		`<img src="javascript:alert(1)">`,
		`<img src="http://insecure.example/a.png">`,
		`<img srcset="javascript:alert(1) 1x, /ok.png 2x">`,
		`<svg/onload=alert(1)>`,
		`<svg><a xlink:href="javascript:alert(1)"><text>x</text></a></svg>`,
		`<math><mtext><img src=x onerror=alert(1)></mtext></math>`,
		`<object data="javascript:alert(1)"></object>`,
		`<embed src="https://evil.example/x.swf">`,
		`<iframe src="https://evil.example"></iframe>`,
		`<form action="https://evil.example"><input name="password"><button>go</button></form>`,
		`<meta http-equiv="refresh" content="0;url=https://evil.example">`,
		`<base href="https://evil.example/">`,
		`<link rel="stylesheet" href="https://evil.example/x.css">`,
		`<style>body{display:none}</style><p>x</p>`,
		`<div style="position:fixed;inset:0;background:url(https://evil.example)">x</div>`,
		`<scr<script></script>ipt>alert(1)</script>`,
		`<p onclick="alert(1)" onmouseover='alert(1)'>x</p>`,
		`<!-- <script>alert(1)</script> --><p>x</p>`,
		`<noscript><p title="</noscript><img src=x onerror=alert(1)>"></noscript>`,
		`<template><script>alert(1)</script></template>`,
		`<details open ontoggle=alert(1)>x</details>`,
		`<video><source onerror="alert(1)"></video>`,
		`<table><tr><td background="javascript:alert(1)">x</td></tr></table>`,
		`<a href="https://ok.example" target="_top">x</a>`,
		`<h2 id="__proto__">x</h2>`,
		`<textarea><script>alert(1)</script></textarea>`,
		`<select><option><script>alert(1)</script></option></select>`,
	}
	for _, in := range cases {
		out := cms.CleanHTML(in)
		assertOnlyAllowed(t, in, out)
		low := strings.ToLower(out)
		for _, bad := range []string{"<script", "onerror", "onload", "onclick", "javascript:", "style=", "<style", "http-equiv"} {
			if strings.Contains(low, bad) {
				t.Errorf("%q survived\nin:  %q\nout: %q", bad, in, out)
			}
		}
	}
}

func TestCleanHTML_KeepsAllowedMarkup(t *testing.T) {
	cases := []struct{ in, want string }{
		{
			`<h2 id="intro">Intro</h2><p>Text <strong>b</strong> <em>i</em> <a href="https://example.com/x?a=1&amp;b=2" title="T">link</a></p>`,
			`<h2 id="content-intro">Intro</h2><p>Text <strong>b</strong> <em>i</em> <a href="https://example.com/x?a=1&amp;b=2" title="T">link</a></p>`,
		},
		{
			`<ul class="list"><li>a</li><li>b</li></ul><ol><li>c</li></ol><blockquote>q</blockquote><hr><p>x<br>y</p>`,
			`<ul class="list"><li>a</li><li>b</li></ul><ol><li>c</li></ol><blockquote>q</blockquote><hr><p>x<br>y</p>`,
		},
		{
			`<img src="/media/a.jpg" alt="A" width="10" height="20" srcset="/media/a-300.jpg 300w, https://cdn.example/a-600.jpg 600w" sizes="100vw" loading="lazy">`,
			`<img src="/media/a.jpg" alt="A" width="10" height="20" srcset="/media/a-300.jpg 300w, https://cdn.example/a-600.jpg 600w" sizes="100vw" loading="lazy">`,
		},
		{
			`<table><thead><tr><th scope="col">H</th></tr></thead><tbody><tr><td colspan="2" rowspan="1">C</td></tr></tbody></table>`,
			`<table><thead><tr><th scope="col">H</th></tr></thead><tbody><tr><td colspan="2" rowspan="1">C</td></tr></tbody></table>`,
		},
		{
			`<a href="mailto:shop@example.com">m</a> <a href="tel:+48123">t</a> <a href="/pages/about">r</a> <a href="#top">f</a> <a href="faq">rel</a>`,
			`<a href="mailto:shop@example.com">m</a> <a href="tel:+48123">t</a> <a href="/pages/about">r</a> <a href="#top">f</a> <a href="faq">rel</a>`,
		},
		{
			`<a href="https://example.com" target="_blank">x</a>`,
			`<a href="https://example.com" target="_blank" rel="noopener noreferrer">x</a>`,
		},
		{
			`<p>a<span style="color:red" onclick="x">b</span> <font color="red">c</font></p>`,
			`<p>a<span>b</span> c</p>`,
		},
		{
			`<pre><code>if a &lt; b {
  return
}</code></pre>`,
			`<pre><code>if a &lt; b {
  return
}</code></pre>`,
		},
		{`<p>Tom &amp; Jerry &lt;3 "quotes"</p>`, `<p>Tom &amp; Jerry &lt;3 &#34;quotes&#34;</p>`},
		{`<h3 id="content-already">x</h3>`, `<h3 id="content-already">x</h3>`},
		{`<img src="x.png" width="10px" loading="soon">`, `<img src="x.png">`},
		{`<form action="/x"><p>Inside</p><input name="q"><button>go</button></form>`, `<p>Inside</p>`},
		{"  ", ""},
	}
	for _, tc := range cases {
		if got := cms.CleanHTML(tc.in); got != tc.want {
			t.Errorf("CleanHTML(%q)\n got: %q\nwant: %q", tc.in, got, tc.want)
		}
	}
}

func TestCleanHTML_Idempotent(t *testing.T) {
	for _, in := range []string{
		"<pre>\n\nleading newlines</pre>",
		`<h2 id="a b">x</h2>`,
		`<p>a<b>b<i>c</b>d</i></p>`,
		`<table><td>no tr</td></table>`,
		`<a href="https://x.example" target="_blank" rel="opener">x</a>`,
		`<p>unclosed <strong>bold`,
	} {
		once := cms.CleanHTML(in)
		if twice := cms.CleanHTML(once); twice != once {
			t.Errorf("not idempotent for %q\nonce:  %q\ntwice: %q", in, once, twice)
		}
	}
}

func TestSanitizeHTML_ReturnsCleanHTML(t *testing.T) {
	got := cms.SanitizeHTML(`<p onclick="x">Hello</p><script>alert(1)</script>`)
	if string(got) != `<p>Hello</p>` {
		t.Fatalf("SanitizeHTML = %q", got)
	}
}

func FuzzCleanHTML(f *testing.F) {
	for _, seed := range []string{
		`<p>x</p>`, `<a href="javascript:alert(1)">x</a>`, `<svg onload=alert(1)>`,
		`<img src=x onerror=alert(1)>`, `<scr<script>ipt>`, `<pre>\nx</pre>`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out := cms.CleanHTML(in)
		assertOnlyAllowed(t, in, out)
		if again := cms.CleanHTML(out); again != out {
			t.Errorf("not idempotent\nin:    %q\nonce:  %q\ntwice: %q", in, out, again)
		}
	})
}
