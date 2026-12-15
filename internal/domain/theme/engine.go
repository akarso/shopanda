package theme

import (
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

// Option configures theme loading.
type Option func(*loadOptions)

type loadOptions struct {
	slots      SlotSource
	fragment   FragmentFunc
	staticURL  StaticURLFunc
	messages   Messages
	themePacks i18n.Layer
	scripts    []string
}

// StaticURLFunc maps a theme static path ("js/x.js") to its public URL,
// usually with a content version for cache busting.
type StaticURLFunc func(rel string) string

// WithStaticURL backs the static_url template function. Without it,
// static_url returns the unversioned "/static/<rel>" path.
func WithStaticURL(fn StaticURLFunc) Option {
	return func(o *loadOptions) {
		o.staticURL = fn
	}
}

// WithSlotSource enables slot template markers backed by source.
func WithSlotSource(source SlotSource) Option {
	return func(o *loadOptions) {
		o.slots = source
	}
}

// Engine loads and renders theme templates.
// Each page template is parsed together with layout.html (if present) so that
// templates like "title" and "content" are scoped per page.
type Engine struct {
	theme       Theme
	pages       map[string]*template.Template
	staticRoots []string

	// messages backs t / tn; with it, pages are unexecuted masters and
	// clones holds one template set per language (PR-2232).
	messages Messages
	// scripts are the msgids the theme's JS uses (PR-2236).
	scripts []string
	mu      sync.Mutex
	clones  map[string]map[string]*template.Template
}

// NewEngine builds an engine from already-resolved inherited templates.
func NewEngine(resolved ResolvedTemplates, meta Theme, opts ...Option) (*Engine, error) {
	var cfg loadOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	messages, err := composeMessages(cfg)
	if err != nil {
		return nil, err
	}
	layoutFile := resolved.LayoutFile

	funcMap := slotFuncMap(cfg.slots)
	for k, v := range fragmentFuncMap(cfg.fragment) {
		funcMap[k] = v
	}
	funcMap["static_url"] = staticURLFunc(cfg.staticURL)
	for k, v := range translateFuncs(nil, "", nil) {
		funcMap[k] = v
	}
	pages := make(map[string]*template.Template, len(resolved.PageFiles))
	for name, pf := range resolved.PageFiles {
		t, err := parsePageTemplate(layoutFile, resolved.PartialFiles, pf, resolved.Layout, funcMap)
		if err != nil {
			return nil, fmt.Errorf("theme: parse %s: %w", filepath.Base(pf), err)
		}
		pages[name] = t
	}

	return &Engine{
		theme:       meta,
		pages:       pages,
		staticRoots: append([]string(nil), resolved.StaticRoots...),
		messages:    messages,
		scripts:     append([]string(nil), cfg.scripts...),
		clones:      map[string]map[string]*template.Template{},
	}, nil
}

// StaticRoots returns inherited static directories, child first.
func (e *Engine) StaticRoots() []string {
	if e == nil {
		return nil
	}
	return append([]string(nil), e.staticRoots...)
}

// StaticURL returns an unversioned /static/ path. Callers that need a
// cache-buster should hash the file at render time (themefs.StaticURL).
func (e *Engine) StaticURL(rel string) string {
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "/")
	return "/static/" + rel
}

// Theme returns the loaded theme metadata.
func (e *Engine) Theme() Theme {
	if e == nil {
		return Theme{}
	}
	return e.theme
}

// Render executes the named page template in lang and writes the result to
// w. The name is the template filename without extension (e.g. "product");
// lang is the request language t / tn translate into (PR-2232).
func (e *Engine) Render(w io.Writer, lang, name string, data interface{}) error {
	if e == nil {
		return fmt.Errorf("theme: engine is nil")
	}
	t, err := e.languagePage(lang, name)
	if err != nil {
		return err
	}
	return t.Execute(w, data)
}

// HasTemplate reports whether a page template with the given name is loaded.
func (e *Engine) HasTemplate(name string) bool {
	if e == nil {
		return false
	}
	_, ok := e.pages[name]
	return ok
}

func parsePageTemplate(layoutFile string, partialFiles map[string]string, pageFile string, layout LayoutConfig, funcMap template.FuncMap) (*template.Template, error) {
	pageSource, err := os.ReadFile(pageFile)
	if err != nil {
		return nil, err
	}
	pageSource = []byte(preprocessTemplateSource(string(pageSource), layout))

	if layoutFile == "" {
		name := filepath.Base(pageFile)
		return template.New(name).Funcs(funcMap).Parse(string(pageSource))
	}

	layoutSource, err := os.ReadFile(layoutFile)
	if err != nil {
		return nil, err
	}
	layoutSource = []byte(preprocessTemplateSource(string(layoutSource), layout))

	layoutName := filepath.Base(layoutFile)
	pageName := filepath.Base(pageFile)
	root := template.New(layoutName).Funcs(funcMap)
	if _, err := root.Parse(string(layoutSource)); err != nil {
		return nil, err
	}
	if err := parsePartialTemplates(root, partialFiles, layout); err != nil {
		return nil, err
	}
	if _, err := root.New(pageName).Parse(string(pageSource)); err != nil {
		return nil, err
	}
	return root, nil
}

func parsePartialTemplates(root *template.Template, partialFiles map[string]string, layout LayoutConfig) error {
	if len(partialFiles) == 0 {
		return nil
	}
	names := make([]string, 0, len(partialFiles))
	for name := range partialFiles {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		source, err := os.ReadFile(partialFiles[name])
		if err != nil {
			return fmt.Errorf("theme: read partial %s: %w", name, err)
		}
		source = []byte(preprocessTemplateSource(string(source), layout))
		if _, err := root.New(name + ".html").Parse(string(source)); err != nil {
			return fmt.Errorf("theme: parse partial %s: %w", name, err)
		}
	}
	return nil
}

// staticURLFunc returns the static_url template function: a theme-relative
// static path in, a public URL out. Used for page scripts that live in
// static/js instead of inline <script> blocks (PR-1334).
func staticURLFunc(fn StaticURLFunc) func(rel string) string {
	return func(rel string) string {
		rel = strings.TrimPrefix(rel, "/")
		if fn != nil {
			return fn(rel)
		}
		return "/static/" + rel
	}
}
