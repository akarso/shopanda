package media

import (
	"context"
	"sort"
	"strings"

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
)

// maxRenditionLookup caps how many assets one ImageRenditions call reads.
const maxRenditionLookup = 50

// Rendition is one stored size of an image (a thumbnail preset).
type Rendition struct {
	Name  string // preset name, e.g. "small", "large"
	URL   string
	Width int // configured preset width; 0 when the preset is no longer configured
}

// ImageRenditions is an asset's original URL plus its stored sizes.
// Sizes are ordered by width (unknown widths last), WebP variants excluded.
type ImageRenditions struct {
	URL   string
	Sizes []Rendition
}

// Size returns the URL of the named rendition, or "" when it is not stored.
func (r ImageRenditions) Size(name string) string {
	for _, s := range r.Sizes {
		if s.Name == name {
			return s.URL
		}
	}
	return ""
}

// ImageRenditions returns the public URLs of the given assets and their
// stored sizes, keyed by asset id. Unknown, private, and blank ids are left
// out; duplicates are read once. At most maxRenditionLookup ids are read.
func (s *Service) ImageRenditions(ctx context.Context, assetIDs []string) (map[string]ImageRenditions, error) {
	out := make(map[string]ImageRenditions)
	for _, raw := range assetIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, seen := out[id]; seen {
			continue
		}
		if len(out) >= maxRenditionLookup {
			break
		}
		asset, err := s.assets.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if asset == nil || domainMedia.IsPrivatePath(asset.Path) {
			continue
		}
		out[id] = s.renditionsOf(*asset)
	}
	return out, nil
}

func (s *Service) renditionsOf(asset domainMedia.Asset) ImageRenditions {
	widths := make(map[string]int, len(s.presets))
	for _, p := range s.presets {
		widths[p.Name] = p.Width
	}
	sizes := make([]Rendition, 0, len(asset.Thumbnails))
	for name, path := range asset.Thumbnails {
		if strings.HasSuffix(name, "_webp") || strings.TrimSpace(path) == "" {
			continue
		}
		sizes = append(sizes, Rendition{Name: name, URL: s.storage.URL(path), Width: widths[name]})
	}
	sort.Slice(sizes, func(i, j int) bool {
		wi, wj := sizes[i].Width, sizes[j].Width
		if (wi == 0) != (wj == 0) {
			return wj == 0
		}
		if wi != wj {
			return wi < wj
		}
		return sizes[i].Name < sizes[j].Name
	})
	return ImageRenditions{URL: s.storage.URL(asset.Path), Sizes: sizes}
}
