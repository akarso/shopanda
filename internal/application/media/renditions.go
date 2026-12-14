package media

import (
	"bytes"
	"context"
	"image"
	_ "image/gif"  // DecodeConfig for uploaded GIFs
	_ "image/jpeg" // DecodeConfig for uploaded JPEGs
	_ "image/png"  // DecodeConfig for uploaded PNGs
	"math"
	"sort"
	"strings"

	_ "golang.org/x/image/webp" // DecodeConfig for uploaded WebP

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
)

// maxRenditionLookup caps how many assets one ImageRenditions call reads.
const maxRenditionLookup = 100

// Meta keys for the original image size, recorded at upload (PR-1991).
const (
	MetaWidth  = "width"
	MetaHeight = "height"
)

// Rendition is one stored size of an image (a thumbnail preset).
type Rendition struct {
	Name  string // preset name, e.g. "small", "large"
	URL   string
	Width int // pixel width; 0 when the preset is no longer configured
}

// ImageRenditions is an asset's original URL plus its stored sizes.
// Sizes are ordered by width (unknown widths last), WebP variants excluded.
type ImageRenditions struct {
	URL    string
	Width  int // original width; 0 when unknown (uploaded before PR-1991)
	Height int
	Sizes  []Rendition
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

// assetBatchFinder is implemented by the postgres asset repo: one query for
// a page of images. Other repos fall back to FindByID per id.
type assetBatchFinder interface {
	FindByIDs(ctx context.Context, ids []string) ([]domainMedia.Asset, error)
}

// ImageRenditions returns the public URLs of the given assets and their
// stored sizes, keyed by asset id. Unknown, private, and blank ids are left
// out; duplicates are read once. At most maxRenditionLookup ids are read.
func (s *Service) ImageRenditions(ctx context.Context, assetIDs []string) (map[string]ImageRenditions, error) {
	ids := uniqueIDs(assetIDs, maxRenditionLookup)
	out := make(map[string]ImageRenditions, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	assets, err := s.findAssets(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, asset := range assets {
		if domainMedia.IsPrivatePath(asset.Path) {
			continue
		}
		out[asset.ID] = s.renditionsOf(asset)
	}
	return out, nil
}

func uniqueIDs(raw []string, limit int) []string {
	seen := make(map[string]bool, len(raw))
	ids := make([]string, 0, len(raw))
	for _, r := range raw {
		id := strings.TrimSpace(r)
		if id == "" || seen[id] {
			continue
		}
		if len(ids) >= limit {
			break
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

func (s *Service) findAssets(ctx context.Context, ids []string) ([]domainMedia.Asset, error) {
	if batch, ok := s.assets.(assetBatchFinder); ok {
		return batch.FindByIDs(ctx, ids)
	}
	assets := make([]domainMedia.Asset, 0, len(ids))
	for _, id := range ids {
		asset, err := s.assets.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if asset != nil {
			assets = append(assets, *asset)
		}
	}
	return assets, nil
}

func (s *Service) renditionsOf(asset domainMedia.Asset) ImageRenditions {
	presets := make(map[string]domainMedia.ThumbnailPreset, len(s.presets))
	for _, p := range s.presets {
		presets[p.Name] = p
	}
	width, height := metaInt(asset.Meta, MetaWidth), metaInt(asset.Meta, MetaHeight)
	sizes := make([]Rendition, 0, len(asset.Thumbnails))
	for name, path := range asset.Thumbnails {
		if strings.HasSuffix(name, "_webp") || strings.TrimSpace(path) == "" {
			continue
		}
		w := 0
		if p, ok := presets[name]; ok {
			w = renditionWidth(p, width, height)
		}
		sizes = append(sizes, Rendition{Name: name, URL: s.storage.URL(path), Width: w})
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
	return ImageRenditions{URL: s.storage.URL(asset.Path), Width: width, Height: height, Sizes: sizes}
}

// renditionWidth is the pixel width the image processor writes for preset p
// from a w×h original. Without the original size it is the preset width.
// "contain" fits inside the box and never enlarges; "cover" and "fill" write
// the box width.
func renditionWidth(p domainMedia.ThumbnailPreset, w, h int) int {
	if p.Fit != "contain" || w <= 0 || h <= 0 {
		return p.Width
	}
	scale := 1.0
	if p.Width > 0 {
		scale = math.Min(scale, float64(p.Width)/float64(w))
	}
	if p.Height > 0 {
		scale = math.Min(scale, float64(p.Height)/float64(h))
	}
	return int(math.Round(float64(w) * scale))
}

// recordImageSize stores the original pixel size in the asset meta. A file
// the decoders cannot read is left without it.
func recordImageSize(asset *domainMedia.Asset, data []byte) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return
	}
	if asset.Meta == nil {
		asset.Meta = map[string]interface{}{}
	}
	asset.Meta[MetaWidth] = cfg.Width
	asset.Meta[MetaHeight] = cfg.Height
}

func metaInt(meta map[string]interface{}, key string) int {
	switch v := meta[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}
