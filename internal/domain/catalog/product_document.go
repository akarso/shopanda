package catalog

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/platform/apperror"
	"golang.org/x/text/language"
)

// ProductDocument is a public PDF from the media library listed on a
// product page (PR-1962c2): a manual, datasheet or certificate.
type ProductDocument struct {
	AssetID string
	// Title is the default title; empty means the file name.
	Title string
	// Titles holds a title per language (BCP 47 tag → title).
	Titles map[string]string
}

const (
	// MaxProductDocuments is the most documents one product lists.
	MaxProductDocuments = 20
	// MaxProductDocumentTitle is the longest title, in characters.
	MaxProductDocumentTitle = 200
	// maxDocumentTitleLanguages bounds Titles (a store has at most 21
	// languages; several stores may share one product).
	maxDocumentTitleLanguages = 50
)

// ProductDocumentRepository stores a product's ordered document list.
type ProductDocumentRepository interface {
	// ListDocuments returns the documents of productID in order; none
	// returns an empty slice.
	ListDocuments(ctx context.Context, productID string) ([]ProductDocument, error)
	// ReplaceDocuments sets the whole ordered list in one transaction. An
	// empty list removes every document.
	ReplaceDocuments(ctx context.Context, productID string, docs []ProductDocument) error
}

// NormalizeProductDocuments trims every field, drops rows without a file
// and empty language titles, and rejects a file listed twice, a title too
// long, an invalid language tag or more than MaxProductDocuments rows.
// Language tags are written in their canonical form (pt-br → pt-BR).
func NormalizeProductDocuments(docs []ProductDocument) ([]ProductDocument, error) {
	out := make([]ProductDocument, 0, len(docs))
	seen := make(map[string]bool, len(docs))
	for _, d := range docs {
		id := strings.TrimSpace(d.AssetID)
		if id == "" {
			continue
		}
		if seen[id] {
			return nil, apperror.Validation("a file is listed twice: " + id)
		}
		seen[id] = true
		title, err := documentTitle(d.Title)
		if err != nil {
			return nil, err
		}
		titles, err := documentTitles(d.Titles)
		if err != nil {
			return nil, err
		}
		out = append(out, ProductDocument{AssetID: id, Title: title, Titles: titles})
	}
	if len(out) > MaxProductDocuments {
		return nil, apperror.Validation(fmt.Sprintf("at most %d documents per product", MaxProductDocuments))
	}
	return out, nil
}

func documentTitle(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	if utf8.RuneCountInString(t) > MaxProductDocumentTitle {
		return "", apperror.Validation(fmt.Sprintf("a document title may be at most %d characters", MaxProductDocumentTitle))
	}
	return t, nil
}

func documentTitles(raw map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(raw))
	for lang, value := range raw {
		title, err := documentTitle(value)
		if err != nil {
			return nil, err
		}
		if title == "" {
			continue
		}
		tag, err := language.Parse(strings.TrimSpace(lang))
		if err != nil {
			return nil, apperror.Validation(fmt.Sprintf("document title language %q is not a valid language tag", strings.TrimSpace(lang)))
		}
		key := tag.String()
		if _, dup := out[key]; dup {
			return nil, apperror.Validation(fmt.Sprintf("document title language %q is given twice", key))
		}
		out[key] = title
	}
	if len(out) > maxDocumentTitleLanguages {
		return nil, apperror.Validation(fmt.Sprintf("at most %d languages per document title", maxDocumentTitleLanguages))
	}
	return out, nil
}

// TitleFor returns the title for lang: its own title, then that of its base
// language (pt for pt-BR), then the default title. Empty means the caller
// shows the file name. Stored tags and the request language (a store
// language) are both canonical BCP 47, and no tag is empty.
func (d ProductDocument) TitleFor(lang string) string {
	if t := d.Titles[lang]; t != "" {
		return t
	}
	if i := strings.IndexByte(lang, '-'); i > 0 {
		if t := d.Titles[lang[:i]]; t != "" {
			return t
		}
	}
	return d.Title
}

// CSVDocumentTitle is a title as the product CSV documents cell carries it
// (PR-1962c3): "|" separates entries there, so it becomes "/". Export writes
// titles so, and import compares an existing product's list so.
func CSVDocumentTitle(title string) string {
	return strings.ReplaceAll(title, "|", "/")
}
