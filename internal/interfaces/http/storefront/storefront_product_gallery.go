package storefront

import (
	"context"
	"fmt"
	"strings"

	mediaApp "github.com/akarso/shopanda/internal/application/media"
)

// productGalleryAttr holds the product's extra images after image_url
// (PR-1990): a list of {"asset_id", "url"} set from the admin product form.
const productGalleryAttr = "gallery_images"

// maxProductGalleryImages caps the gallery, main image included.
const maxProductGalleryImages = 20

// ImageRenditionLookup returns the stored sizes of media assets by id.
// *media.Service implements it.
type ImageRenditionLookup interface {
	ImageRenditions(ctx context.Context, assetIDs []string) (map[string]mediaApp.ImageRenditions, error)
}

// WithImageRenditions lets the product gallery use the stored thumbnail and
// large sizes. Without it every gallery image uses its original URL.
func (h *StorefrontHandler) WithImageRenditions(lookup ImageRenditionLookup) *StorefrontHandler {
	h.imageRenditions = lookup
	return h
}

// StorefrontGalleryImage is one picture of the product gallery.
type StorefrontGalleryImage struct {
	URL      string // shown in the main frame
	ThumbURL string // thumbnail strip; the small size when stored
	ZoomURL  string // overlay; the large size when stored
	Label    string // "Image 2 of 3"
}

type productImageRef struct {
	assetID string
	url     string
}

// productImageRefs lists image_url first, then gallery_images, without
// blanks or repeated URLs.
func productImageRefs(attrs map[string]interface{}) []productImageRef {
	var refs []productImageRef
	seen := map[string]bool{}
	add := func(assetID, url string) {
		url = strings.TrimSpace(url)
		if url == "" || seen[url] || len(refs) >= maxProductGalleryImages {
			return
		}
		seen[url] = true
		refs = append(refs, productImageRef{assetID: strings.TrimSpace(assetID), url: url})
	}
	if attrs == nil {
		return nil
	}
	mainAsset, _ := attrs["image_asset_id"].(string)
	add(mainAsset, imageURLFromAttrs(attrs))
	list, _ := attrs[productGalleryAttr].([]interface{})
	for _, item := range list {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		assetID, _ := entry["asset_id"].(string)
		url, _ := entry["url"].(string)
		add(assetID, url)
	}
	return refs
}

// storefrontProductGallery builds the gallery. A failed size lookup is logged
// by the caller's logger and the original URLs are used.
func (h *StorefrontHandler) storefrontProductGallery(ctx context.Context, attrs map[string]interface{}) []StorefrontGalleryImage {
	refs := productImageRefs(attrs)
	if len(refs) == 0 {
		return nil
	}
	var sizes map[string]mediaApp.ImageRenditions
	if h.imageRenditions != nil {
		ids := make([]string, 0, len(refs))
		for _, ref := range refs {
			if ref.assetID != "" {
				ids = append(ids, ref.assetID)
			}
		}
		if len(ids) > 0 {
			found, err := h.imageRenditions.ImageRenditions(ctx, ids)
			if err != nil && h.log != nil {
				h.log.Warn("storefront.gallery.renditions_failed", map[string]interface{}{"error": err.Error()})
			}
			sizes = found
		}
	}
	out := make([]StorefrontGalleryImage, 0, len(refs))
	for i, ref := range refs {
		img := StorefrontGalleryImage{
			URL:      ref.url,
			ThumbURL: ref.url,
			ZoomURL:  ref.url,
			Label:    fmt.Sprintf("Image %d of %d", i+1, len(refs)),
		}
		if r, ok := sizes[ref.assetID]; ok && ref.assetID != "" {
			if small := r.Size("small"); small != "" {
				img.ThumbURL = small
			}
			if large := r.Size("large"); large != "" {
				img.ZoomURL = large
			}
		}
		out = append(out, img)
	}
	return out
}
