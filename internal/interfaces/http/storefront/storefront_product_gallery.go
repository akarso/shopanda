package storefront

import (
	"context"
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
	SrcSet   string // main frame srcset (PR-1991); empty without stored sizes
	Sizes    string
	ThumbURL string // thumbnail strip; the small size when stored
	ZoomURL  string // overlay; the large size when stored
	Label    string // "Image 2 of 3"
}

type productImageRef struct {
	assetID string
	url     string
	size    string // size choice; only the featured image has one
}

// productImageRefs lists image_url first, then gallery_images, without
// blanks or repeated URLs.
func productImageRefs(attrs map[string]interface{}) []productImageRef {
	var refs []productImageRef
	seen := map[string]bool{}
	add := func(assetID, url, size string) {
		url = strings.TrimSpace(url)
		if url == "" || seen[url] || len(refs) >= maxProductGalleryImages {
			return
		}
		seen[url] = true
		refs = append(refs, productImageRef{assetID: strings.TrimSpace(assetID), url: url, size: size})
	}
	if attrs == nil {
		return nil
	}
	main := attachmentFromMap(attrs, "image_url")
	add(main.assetID, main.url, main.size)
	list, _ := attrs[productGalleryAttr].([]interface{})
	for _, item := range list {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		assetID, _ := entry["asset_id"].(string)
		url, _ := entry["url"].(string)
		add(assetID, url, "")
	}
	return refs
}

// storefrontProductGallery builds the gallery. A failed size lookup is logged
// and the original URLs are used. The main frame follows the featured
// image's size choice; other images use auto (srcset).
func (h *StorefrontHandler) storefrontProductGallery(ctx context.Context, attrs map[string]interface{}) []StorefrontGalleryImage {
	refs := productImageRefs(attrs)
	if len(refs) == 0 {
		return nil
	}
	attachments := make([]imageAttachment, len(refs))
	for i, ref := range refs {
		attachments[i] = imageAttachment{url: ref.url, assetID: ref.assetID, size: ref.size}
	}
	sizes := h.lookupRenditions(ctx, attachments)
	out := make([]StorefrontGalleryImage, 0, len(refs))
	for i, ref := range refs {
		main := pickImageSource(attachments[i], renditionsFor(sizes, ref.assetID), sizesProductMain)
		img := StorefrontGalleryImage{
			URL:      main.Src,
			SrcSet:   main.SrcSet,
			Sizes:    main.Sizes,
			ThumbURL: ref.url,
			ZoomURL:  ref.url,
			Label:    h.T(ctx, "Image {n} of {total}", "n", i+1, "total", len(refs)),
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
