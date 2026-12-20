package media

import (
	"context"

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
)

// maxDocumentLookup bounds one PublicDocuments call (a product lists at
// most 20 documents).
const maxDocumentLookup = 100

// PublicDocuments returns the public PDFs among assetIDs, keyed by id
// (PR-1962c2). Unknown, private, non-PDF and blank ids are left out;
// duplicates are read once. At most maxDocumentLookup ids are read.
func (s *Service) PublicDocuments(ctx context.Context, assetIDs []string) (map[string]domainMedia.PublicDocument, error) {
	ids := uniqueIDs(assetIDs, maxDocumentLookup)
	assets, err := s.findAssets(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]domainMedia.PublicDocument, len(assets))
	for _, a := range assets {
		if a.MimeType != "application/pdf" || domainMedia.IsPrivatePath(a.Path) {
			continue
		}
		out[a.ID] = domainMedia.PublicDocument{ID: a.ID, Filename: a.Filename, URL: s.storage.URL(a.Path), Size: a.Size}
	}
	return out, nil
}
