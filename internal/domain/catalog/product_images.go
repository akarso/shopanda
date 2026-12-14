package catalog

import "strings"

// Product image attributes set from the admin product form (PR-1990):
// image_url + image_asset_id are the featured image, gallery_images the
// extra images in order as a list of {"asset_id", "url"}.
const (
	AttrImageURL      = "image_url"
	AttrImageAssetID  = "image_asset_id"
	AttrGalleryImages = "gallery_images"
)

// MaxGalleryImages caps gallery_images; with the featured image the
// storefront shows at most 20.
const MaxGalleryImages = 19

// GalleryImage is one entry of gallery_images.
type GalleryImage struct {
	AssetID string
	URL     string
}

// ProductImageURL returns the featured image URL, or "".
func ProductImageURL(attrs map[string]interface{}) string {
	s, _ := attrs[AttrImageURL].(string)
	return strings.TrimSpace(s)
}

// ProductGalleryImages returns the gallery entries that have a URL, in order.
func ProductGalleryImages(attrs map[string]interface{}) []GalleryImage {
	list, _ := attrs[AttrGalleryImages].([]interface{})
	var out []GalleryImage
	for _, item := range list {
		entry, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		u, _ := entry["url"].(string)
		assetID, _ := entry["asset_id"].(string)
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, GalleryImage{AssetID: strings.TrimSpace(assetID), URL: u})
		}
	}
	return out
}

// GalleryAttrValue is the gallery_images attribute value for images.
func GalleryAttrValue(images []GalleryImage) []interface{} {
	out := make([]interface{}, len(images))
	for i, img := range images {
		out[i] = map[string]interface{}{"asset_id": img.AssetID, "url": img.URL}
	}
	return out
}
