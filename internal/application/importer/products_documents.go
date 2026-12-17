package importer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// DocumentResolver matches a document URL to the id of a public PDF in the
// media library. *media.URLResolver implements it.
type DocumentResolver interface {
	ResolveDocumentURL(ctx context.Context, url string) (assetID string, err error)
}

// DocumentStore reads and replaces a product's documents.
// *postgres.ProductDocumentRepo implements it.
type DocumentStore interface {
	ListDocuments(ctx context.Context, productID string) ([]catalog.ProductDocument, error)
	ReplaceDocuments(ctx context.Context, productID string, docs []catalog.ProductDocument) error
}

// WithDocuments lets the documents column set the PDF documents of new
// products (PR-1962c3). resolver may be nil when media storage is not
// available; a row that sets documents then fails, like one without the
// store.
func (imp *ProductImporter) WithDocuments(store DocumentStore, resolver DocumentResolver) *ProductImporter {
	imp.documents = store
	imp.documentURLs = resolver
	return imp
}

// documentTitleSep separates a document URL from its title in a cell.
const documentTitleSep = "::"

// csvDocument is one entry of a documents cell.
type csvDocument struct {
	url, title string
}

// parseDocuments splits the documents cell on "|" (blank parts dropped);
// each part is a URL, optionally followed by "::" and a title. A repeated
// URL or more than catalog.MaxProductDocuments is a row error.
func (row *productImportRow) parseDocuments(raw string) {
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, "|") {
		d := splitDocument(part)
		if d.url == "" {
			if d.title != "" {
				row.documentErrs = append(row.documentErrs, "documents has a title without a URL: "+d.title)
			}
			continue
		}
		if seen[d.url] {
			row.documentErrs = append(row.documentErrs, "documents repeats "+d.url)
			continue
		}
		seen[d.url] = true
		row.documents = append(row.documents, d)
	}
	if len(row.documents) > catalog.MaxProductDocuments {
		row.documentErrs = append(row.documentErrs, fmt.Sprintf("documents has %d files (at most %d)", len(row.documents), catalog.MaxProductDocuments))
	}
}

// splitDocument cuts "URL::Title" at the first "::" after an IPv6 host's
// closing bracket, so "http://[::1]/x.pdf" stays one URL.
func splitDocument(part string) csvDocument {
	from := strings.LastIndex(part, "]") + 1
	i := strings.Index(part[from:], documentTitleSep)
	if i < 0 {
		return csvDocument{url: strings.TrimSpace(part)}
	}
	i += from
	return csvDocument{url: strings.TrimSpace(part[:i]), title: strings.TrimSpace(part[i+len(documentTitleSep):])}
}

// documentsKey is the row's list in one canonical cell, for slug consensus.
func (row productImportRow) documentsKey() string {
	parts := make([]string, len(row.documents))
	for i, d := range row.documents {
		parts[i] = d.url
		if d.title != "" {
			parts[i] += documentTitleSep + d.title
		}
	}
	return strings.Join(parts, "|")
}

// groupDocuments agrees the documents cell for a slug group: every row
// carries the same list (blanks count as no documents when any row sets one).
func groupDocuments(slug string, rows []productImportRow) (string, []string) {
	value, conflict, seen := slugGroupConsensus(rows, productImportRow.documentsKey, "")
	if conflict {
		return "", []string{fmt.Sprintf("conflicting documents values for slug %q: %s (empty cells count as no documents when any documents is set)", slug, strings.Join(seen, ", "))}
	}
	return value, nil
}

// resolveDocuments matches each URL of a group's documents cell to its
// media library PDF and checks the list like the admin does.
func (imp *ProductImporter) resolveDocuments(ctx context.Context, key string, cache map[string]resolvedAsset) ([]catalog.ProductDocument, []string) {
	if key == "" {
		return nil, nil
	}
	if imp.documents == nil {
		return nil, []string{"documents need the product documents store (not available to this import)"}
	}
	if imp.documentURLs == nil {
		return nil, []string{"documents need the media library (media storage is not available to this import)"}
	}
	var errs []string
	var docs []catalog.ProductDocument
	for _, part := range strings.Split(key, "|") {
		d := splitDocument(part)
		r, ok := cache[d.url]
		if !ok {
			r.assetID, r.err = imp.documentURLs.ResolveDocumentURL(ctx, d.url)
			cache[d.url] = r
		}
		if r.err != nil {
			errs = append(errs, fmt.Sprintf("documents %q: %v", d.url, r.err))
			continue
		}
		docs = append(docs, catalog.ProductDocument{AssetID: r.assetID, Title: d.title})
	}
	if len(errs) > 0 {
		return nil, errs
	}
	docs, err := catalog.NormalizeProductDocuments(docs)
	var ae *apperror.Error
	if errors.As(err, &ae) {
		return nil, []string{"documents: " + ae.Message}
	}
	return docs, nil
}

// existingDocumentMismatches compares a set list with the stored one of an
// existing product (files in order and default titles, as export writes
// them); CSV does not update documents.
func (imp *ProductImporter) existingDocumentMismatches(ctx context.Context, existing *catalog.Product, docs []catalog.ProductDocument) []string {
	if len(docs) == 0 {
		return nil
	}
	stored, err := imp.documents.ListDocuments(ctx, existing.ID)
	if err != nil {
		return []string{fmt.Sprintf("documents: load stored list: %v", err)}
	}
	same := len(stored) == len(docs)
	for i := 0; same && i < len(docs); i++ {
		same = stored[i].AssetID == docs[i].AssetID && catalog.CSVDocumentTitle(stored[i].Title) == docs[i].Title
	}
	if !same {
		return []string{fmt.Sprintf("documents updates via CSV are not supported (product %q has a different documents list)", existing.Slug)}
	}
	return nil
}

// pendingDocuments is the list of a product created in this run, saved
// after every product of the file is created.
type pendingDocuments struct {
	slug  string
	lines []int
	docs  []catalog.ProductDocument
}

// saveDocuments sets the list of each created product. A failure is a row
// error; the product stays, without documents.
func (imp *ProductImporter) saveDocuments(ctx context.Context, pending []pendingDocuments, created map[string]string, result *Result) {
	for _, pd := range pending {
		productID, ok := created[pd.slug]
		if !ok {
			continue
		}
		if err := imp.documents.ReplaceDocuments(ctx, productID, pd.docs); err != nil {
			for _, line := range pd.lines {
				result.Errors = append(result.Errors, fmt.Sprintf("line %d: documents: save: %v", line, err))
			}
		}
	}
}
