package i18nfs

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/theme"
)

// ExtractOptions are the directories i18n extract scans (PR-2233).
type ExtractOptions struct {
	TemplateDirs []string // *.html theme templates: t / tn
	JSDirs       []string // *.js: t('…') / tn('…', n)
	GoDirs       []string // *.go (not _test.go): calls named T / Tn
}

// Extraction is every msgid found, in scan order (templates, JS, Go; files
// by path), and the calls whose msgid is not a literal.
type Extraction struct {
	Msgids   []i18n.Msgid
	Warnings []string
}

// Extract scans the directories. A directory that does not exist is an
// error; testdata, vendor, node_modules and dot directories, _test.go and
// minified *.min.js files (vendored code) are skipped.
func Extract(opts ExtractOptions) (Extraction, error) {
	var res Extraction
	scan := func(dirs []string, ext string, fn func(path string, data []byte) ([]i18n.Msgid, []string, error)) error {
		for _, dir := range dirs {
			files, err := listFiles(dir, ext)
			if err != nil {
				return err
			}
			for _, path := range files {
				data, err := os.ReadFile(path)
				if err != nil {
					return fmt.Errorf("i18n extract: %w", err)
				}
				ids, warnings, err := fn(path, data)
				if err != nil {
					return fmt.Errorf("i18n extract: %w", err)
				}
				res.Msgids = append(res.Msgids, ids...)
				res.Warnings = append(res.Warnings, warnings...)
			}
		}
		return nil
	}
	if err := scan(opts.TemplateDirs, ".html", func(p string, d []byte) ([]i18n.Msgid, []string, error) {
		return theme.TemplateMsgids(p, string(d))
	}); err != nil {
		return Extraction{}, err
	}
	if err := scan(opts.JSDirs, ".js", func(p string, d []byte) ([]i18n.Msgid, []string, error) {
		ids, w := JSMsgids(p, d)
		return ids, w, nil
	}); err != nil {
		return Extraction{}, err
	}
	if err := scan(opts.GoDirs, ".go", GoMsgids); err != nil {
		return Extraction{}, err
	}
	return res, nil
}

func listFiles(dir, ext string) ([]string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("i18n extract: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("i18n extract: %s is not a directory", dir)
	}
	var out []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != dir && (name == "testdata" || name == "vendor" || name == "node_modules" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(name) == ext && !strings.HasSuffix(name, "_test.go") && !strings.HasSuffix(name, ".min.js") {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("i18n extract: %w", err)
	}
	sort.Strings(out)
	return out, nil
}

// GoMsgids finds calls to a function or method named T or Tn. The msgid is
// the first quoted-string argument; a call without one is a warning.
func GoMsgids(name string, src []byte) ([]i18n.Msgid, []string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		return nil, nil, err
	}
	var ids []i18n.Msgid
	var warnings []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var fn string
		switch f := call.Fun.(type) {
		case *ast.Ident:
			fn = f.Name
		case *ast.SelectorExpr:
			fn = f.Sel.Name
		}
		if fn != "T" && fn != "Tn" {
			return true
		}
		p := fset.Position(call.Pos())
		pos := fmt.Sprintf("%s:%d", name, p.Line)
		for _, arg := range call.Args {
			lit, ok := arg.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			s, err := strconv.Unquote(lit.Value)
			if err == nil {
				ids = append(ids, i18n.Msgid{ID: s, Plural: fn == "Tn", Pos: pos})
				return true
			}
		}
		warnings = append(warnings, fmt.Sprintf("%s: %s call has no quoted msgid", pos, fn))
		return true
	})
	return ids, warnings, nil
}

var (
	jsCallRE = regexp.MustCompile(`(^|[^\w$.])(tn?)\(\s*`)
	jsLitRE  = regexp.MustCompile("^(?:\"(?:[^\"\\\\\\n]|\\\\.)*\"|'(?:[^'\\\\\\n]|\\\\.)*'|`(?:[^`\\\\$]|\\\\.)*`)")
	jsDefRE  = regexp.MustCompile(`function\s*$`)
)

// JSMsgids finds t('…') and tn('…', n) calls with a quoted msgid (”, "" or
// a template literal without ${}). Method calls (x.t()) and the function
// definition are skipped; another t( call is a warning.
func JSMsgids(name string, src []byte) ([]i18n.Msgid, []string) {
	text := string(src)
	var ids []i18n.Msgid
	var warnings []string
	for _, m := range jsCallRE.FindAllStringSubmatchIndex(text, -1) {
		fnStart, fnEnd, argStart := m[4], m[5], m[1]
		if jsDefRE.MatchString(text[:fnStart]) {
			continue
		}
		fn := text[fnStart:fnEnd]
		pos := fmt.Sprintf("%s:%d", name, strings.Count(text[:fnStart], "\n")+1)
		lit := jsLitRE.FindString(text[argStart:])
		if lit == "" {
			warnings = append(warnings, fmt.Sprintf("%s: %s call has no quoted msgid", pos, fn))
			continue
		}
		ids = append(ids, i18n.Msgid{ID: unescapeJS(lit[1 : len(lit)-1]), Plural: fn == "tn", Pos: pos})
	}
	return ids, warnings
}

func unescapeJS(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// ScriptMsgids returns the sorted msgids of t('…') calls in the *.js files
// under dir (not *.min.js), for a theme's script messages (PR-2236). tn
// calls are left out: scripts have no plural forms yet. A missing dir has
// none.
func ScriptMsgids(dir string) ([]string, error) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, nil
	}
	files, err := listFiles(dir, ".js")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("i18n scripts: %w", err)
		}
		ids, _ := JSMsgids(path, src)
		for _, id := range ids {
			if !id.Plural && !seen[id.ID] {
				seen[id.ID] = true
				out = append(out, id.ID)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}
