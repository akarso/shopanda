package storefront_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontFoundation_TokensAndFont(t *testing.T) {
	root := repoThemesRoot(t)
	css, err := os.ReadFile(filepath.Join(root, "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(css)
	for _, needle := range []string{
		"--surface: #f7f4ef",
		"--bg: var(--surface)",
		"--accent-deep: var(--accent)",
		"--radius-lg: var(--radius-surface)",
		"--radius-md: var(--radius-control)",
		"--radius-sm: var(--radius-chip)",
		"--shadow: var(--shadow-popover)",
		"--font-display: Newsreader",
		"box-shadow: var(--shadow-popover)",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("style.css missing %q", needle)
		}
	}
	for _, gone := range []string{
		"#b5542f",
		"#f6f0e8",
		"Avenir Next",
		"newsreader-600.woff2",
		"backdrop-filter",
		"box-shadow: var(--shadow);",
	} {
		if strings.Contains(body, gone) {
			t.Fatalf("style.css still has %q", gone)
		}
	}
	if strings.Count(body, "Iowan Old Style") != 1 {
		t.Fatalf("Iowan Old Style should remain once as a display fallback, got %d", strings.Count(body, "Iowan Old Style"))
	}
	layout, err := os.ReadFile(filepath.Join(root, "default", "templates", "layout.html"))
	if err != nil {
		t.Fatal(err)
	}
	layoutText := string(layout)
	for _, needle := range []string{`as="font"`, ".Layout.DisplayFontURL", ".Layout.FontFaces", ".Family", ".Layout.CSPNonce", `src:url("{{ .URL }}")`} {
		if !strings.Contains(layoutText, needle) {
			t.Fatalf("layout.html missing %q", needle)
		}
	}
	if strings.Contains(layoutText, "font-family:Newsreader") || strings.Contains(layoutText, `font-family:"Newsreader"`) {
		t.Fatal("layout.html must take the face name from FontFaces, not a hard-coded family")
	}
	starter, err := os.ReadFile(filepath.Join(root, "_starter", "static", "css", "custom.css"))
	if err != nil {
		t.Fatal(err)
	}
	starterText := string(starter)
	for _, needle := range []string{
		"--surface:",
		"--text:",
		"--accent:",
		"--font-display:",
		"--radius-lg is 8px",
		"--radius-md is 4px",
		"Replace layout.html",
	} {
		if !strings.Contains(starterText, needle) {
			t.Fatalf("starter custom.css missing %q", needle)
		}
	}
	license, err := os.ReadFile(filepath.Join(root, "default", "static", "fonts", "OFL.txt"))
	if err != nil {
		t.Fatal(err)
	}
	licenseText := string(license)
	if !strings.Contains(licenseText, "SIL OPEN FONT LICENSE") || !strings.Contains(licenseText, "Newsreader") {
		t.Fatal("font directory must ship the Newsreader license")
	}
	if strings.Index(licenseText, "SIL OPEN FONT LICENSE") > 800 {
		t.Fatal("license body should follow the copyright notice")
	}
	for _, name := range []string{
		"newsreader-400.woff2",
		"newsreader-600.woff2",
		"newsreader-ext-400.woff2",
		"newsreader-ext-600.woff2",
	} {
		if _, err := os.Stat(filepath.Join(root, "default", "static", "fonts", name)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStorefrontFoundation_PreloadMatchesFontFace(t *testing.T) {
	body := renderThemeHome(t, loadDefaultTheme(t))
	assertDisplayFontPreload(t, body)
}

func TestStorefrontFoundation_FontStyleUsesCSPNonce(t *testing.T) {
	st := testStore(t)
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	).WithCSPEnabled(true)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	csp := rec.Header().Get("Content-Security-Policy")
	nonce := cspNonce(csp)
	if nonce == "" {
		t.Fatalf("CSP header = %q", csp)
	}
	if strings.Contains(csp, "style-src") {
		t.Fatal("style-src is not set; the font style relies on that staying absent until it allows this nonce")
	}
	body := rec.Body.String()
	nonceHTML := strings.ReplaceAll(nonce, "+", "&#43;")
	styleAt := strings.Index(body, "<style")
	if styleAt < 0 {
		t.Fatalf("missing font style:\n%s", body)
	}
	styleEnd := strings.Index(body[styleAt:], ">")
	styleTag := body[styleAt : styleAt+styleEnd]
	if !strings.Contains(styleTag, `nonce="`+nonceHTML+`"`) {
		t.Fatalf("font style tag = %q, want nonce %q", styleTag, nonceHTML)
	}
}

func TestStorefrontFoundation_OmitsPreloadWhenFontMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "theme.yaml"), []byte("name: bare\nversion: \"0.1.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tpl := filepath.Join(dir, "templates")
	if err := os.MkdirAll(tpl, 0o755); err != nil {
		t.Fatal(err)
	}
	layout := `<!DOCTYPE html><html><head>{{ if .Layout.DisplayFontURL }}<link rel="preload" href="{{ .Layout.DisplayFontURL }}" as="font" type="font/woff2" crossorigin>{{ end }}{{ range .Layout.FontFaces }}<style>@font-face{src:url("{{ .URL }}");}</style>{{ end }}</head><body>{{ template "content" . }}</body></html>`
	if err := os.WriteFile(filepath.Join(tpl, "layout.html"), []byte(layout), 0o644); err != nil {
		t.Fatal(err)
	}
	home := `{{ define "title" }}Home{{ end }}{{ define "content" }}<h1>Home</h1>{{ end }}{{ template "layout.html" . }}`
	if err := os.WriteFile(filepath.Join(tpl, "home.html"), []byte(home), 0o644); err != nil {
		t.Fatal(err)
	}
	engine, err := themeapp.Load(dir, theme.WithSlotSource(nil))
	if err != nil {
		t.Fatal(err)
	}
	body := renderThemeHome(t, engine)
	if strings.Contains(body, "preload") || strings.Contains(body, "@font-face") || strings.Contains(body, "newsreader") {
		t.Fatalf("missing font must omit the preload and the face:\n%s", body)
	}
}

func renderThemeHome(t *testing.T, engine *theme.Engine) string {
	t.Helper()
	st := testStore(t)
	h := storefront.NewStorefrontHandler(
		engine,
		&mockStorefrontRepo{},
		newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func assertDisplayFontPreload(t *testing.T, body string) {
	t.Helper()
	href := preloadHref(body)
	if href == "" {
		t.Fatalf("missing display-font preload:\n%s", body)
	}
	if !strings.Contains(href, "/static/fonts/newsreader-600.woff2?v=") {
		t.Fatalf("preload href = %q", href)
	}
	faces := fontFaceDecls(body)
	if len(faces) != 4 {
		t.Fatalf("font faces = %d, want 4:\n%s", len(faces), body)
	}
	var latin, ext string
	seen := map[string]bool{}
	wantFamily := displayFamilyToken(t)
	for _, name := range []string{
		"newsreader-400.woff2?v=",
		"newsreader-ext-400.woff2?v=",
		"newsreader-600.woff2?v=",
		"newsreader-ext-600.woff2?v=",
	} {
		for _, face := range faces {
			if face.family != wantFamily {
				t.Fatalf("face family = %q, want CSS --font-display %q", face.family, wantFamily)
			}
			if strings.Contains(face.url, name) {
				seen[name] = true
			}
		}
	}
	for _, name := range []string{
		"newsreader-400.woff2?v=",
		"newsreader-ext-400.woff2?v=",
		"newsreader-600.woff2?v=",
		"newsreader-ext-600.woff2?v=",
	} {
		if !seen[name] {
			t.Fatalf("missing face %s in:\n%s", name, body)
		}
	}
	for _, face := range faces {
		switch {
		case strings.Contains(face.url, "newsreader-600.woff2"):
			latin = face.ranges
			if face.url != href {
				t.Fatalf("preload %q does not match @font-face src %q", href, face.url)
			}
		case strings.Contains(face.url, "newsreader-ext-600.woff2"):
			ext = face.ranges
		}
	}
	if !unicodeRangeContains(latin, '\u00f3') || unicodeRangeContains(latin, '\u0105') {
		t.Fatalf("latin range should cover ó and not ą: %s", latin)
	}
	if !unicodeRangeContains(ext, '\u0105') || unicodeRangeContains(ext, '\u00f3') {
		t.Fatalf("extended range should cover ą and not ó: %s", ext)
	}
}

func preloadHref(body string) string {
	const marker = `rel="preload"`
	i := strings.Index(body, marker)
	if i < 0 {
		return ""
	}
	start := strings.LastIndex(body[:i], "<link")
	endRel := strings.Index(body[i:], ">")
	if start < 0 || endRel < 0 {
		return ""
	}
	tag := body[start : i+endRel]
	if !strings.Contains(tag, `as="font"`) || !strings.Contains(tag, "crossorigin") {
		return ""
	}
	return htmlAttr(tag, "href")
}

type fontFaceDecl struct {
	family string
	url    string
	ranges string
}

func fontFaceDecls(body string) []fontFaceDecl {
	parts := strings.Split(body, "@font-face{")
	var out []fontFaceDecl
	for _, part := range parts[1:] {
		family := between(part, `font-family:"`, `"`)
		if family == "" {
			family = strings.TrimSpace(between(part, "font-family:", ";"))
		}
		out = append(out, fontFaceDecl{
			family: family,
			url:    between(part, `src:url("`, `")`),
			ranges: strings.TrimSpace(between(part, "unicode-range:", ";")),
		})
	}
	return out
}

func displayFamilyToken(t *testing.T) string {
	t.Helper()
	css, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	const marker = "--font-display:"
	i := strings.Index(string(css), marker)
	if i < 0 {
		t.Fatal("style.css missing --font-display")
	}
	rest := string(css)[i+len(marker):]
	end := strings.Index(rest, ";")
	if end < 0 {
		t.Fatal("--font-display has no terminator")
	}
	name := strings.TrimSpace(strings.Split(rest[:end], ",")[0])
	name = strings.Trim(name, `"'`)
	if name == "" {
		t.Fatal("empty --font-display family")
	}
	return name
}

func cspNonce(header string) string {
	const marker = "nonce-"
	i := strings.Index(header, marker)
	if i < 0 {
		return ""
	}
	rest := header[i+len(marker):]
	end := strings.Index(rest, "'")
	if end < 0 {
		return ""
	}
	return rest[:end]
}

func between(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	s = s[i+len(start):]
	j := strings.Index(s, end)
	if j < 0 {
		return ""
	}
	return s[:j]
}

func htmlAttr(tag, name string) string {
	key := name + `="`
	i := strings.Index(tag, key)
	if i < 0 {
		return ""
	}
	rest := tag[i+len(key):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func unicodeRangeContains(spec string, r rune) bool {
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		part = strings.TrimPrefix(part, "U+")
		part = strings.TrimPrefix(part, "u+")
		loHi := strings.Split(part, "-")
		if len(loHi) == 0 || loHi[0] == "" {
			continue
		}
		lo, err := strconv.ParseInt(loHi[0], 16, 32)
		if err != nil {
			continue
		}
		hi := lo
		if len(loHi) == 2 {
			hi, err = strconv.ParseInt(loHi[1], 16, 32)
			if err != nil {
				continue
			}
		}
		if int32(r) >= int32(lo) && int32(r) <= int32(hi) {
			return true
		}
	}
	return false
}
