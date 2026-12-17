package importer

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

// resolvedAsset caches one image or document resolver answer per URL for an
// import run.
type resolvedAsset struct {
	assetID string
	err     error
}

// parseGallery splits gallery_images on "|" (blank parts dropped). More than
// catalog.MaxGalleryImages or a repeated URL is a row error.
func (row *productImportRow) parseGallery(raw string) {
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, "|") {
		u := strings.TrimSpace(part)
		if u == "" {
			continue
		}
		if seen[u] {
			row.galleryErrs = append(row.galleryErrs, "gallery_images repeats "+u)
			continue
		}
		seen[u] = true
		row.gallery = append(row.gallery, u)
	}
	if len(row.gallery) > catalog.MaxGalleryImages {
		row.galleryErrs = append(row.galleryErrs, fmt.Sprintf("gallery_images has %d images (at most %d)", len(row.gallery), catalog.MaxGalleryImages))
	}
}

func (row productImportRow) galleryKey() string { return strings.Join(row.gallery, "|") }

// groupImages agrees image_url and gallery_images for a slug group: a set
// cell wins, blanks count as no image. Returns row errors when rows disagree.
func groupImages(slug string, rows []productImportRow) (image, gallery string, errs []string) {
	image, imageConflict, imageSeen := slugGroupConsensus(rows, func(r productImportRow) string { return r.imageURL }, "")
	if imageConflict {
		errs = append(errs, fmt.Sprintf("conflicting image_url values for slug %q: %s (empty cells count as no image when any image_url is set)", slug, strings.Join(imageSeen, ", ")))
	}
	gallery, galleryConflict, gallerySeen := slugGroupConsensus(rows, productImportRow.galleryKey, "")
	if galleryConflict {
		errs = append(errs, fmt.Sprintf("conflicting gallery_images values for slug %q: %s (empty cells count as no gallery when any gallery_images is set)", slug, strings.Join(gallerySeen, ", ")))
	}
	return image, gallery, errs
}

func existingImageMismatches(existing *catalog.Product, image, gallery string) []string {
	var out []string
	if stored := catalog.ProductImageURL(existing.Attributes); image != "" && image != stored {
		out = append(out, fmt.Sprintf(
			"image_url updates via CSV are not supported (product %q has image_url %q, CSV has %q)",
			existing.Slug, stored, image,
		))
	}
	if stored := galleryURLs(catalog.ProductGalleryImages(existing.Attributes)); gallery != "" && gallery != stored {
		out = append(out, fmt.Sprintf(
			"gallery_images updates via CSV are not supported (product %q has gallery_images %q, CSV has %q)",
			existing.Slug, stored, gallery,
		))
	}
	return out
}

func galleryURLs(images []catalog.GalleryImage) string {
	urls := make([]string, len(images))
	for i, img := range images {
		urls[i] = img.URL
	}
	return strings.Join(urls, "|")
}

// applyImportImages sets the featured image and gallery of a new product,
// matching each URL to its media library asset.
func (imp *ProductImporter) applyImportImages(ctx context.Context, p *catalog.Product, image, gallery string, cache map[string]resolvedAsset) []string {
	if image == "" && gallery == "" {
		return nil
	}
	if imp.images == nil {
		return []string{"image_url and gallery_images need the media library (media storage is not available to this import)"}
	}
	resolve := func(u string) (string, error) {
		r, ok := cache[u]
		if !ok {
			r.assetID, r.err = imp.images.ResolveImageURL(ctx, u)
			cache[u] = r
		}
		return r.assetID, r.err
	}
	var errs []string
	attrs := map[string]interface{}{}
	if image != "" {
		assetID, err := resolve(image)
		if err != nil {
			errs = append(errs, fmt.Sprintf("image_url %q: %v", image, err))
		}
		attrs[catalog.AttrImageURL] = image
		attrs[catalog.AttrImageAssetID] = assetID
	}
	if gallery != "" {
		var images []catalog.GalleryImage
		for _, u := range strings.Split(gallery, "|") {
			assetID, err := resolve(u)
			if err != nil {
				errs = append(errs, fmt.Sprintf("gallery_images %q: %v", u, err))
			}
			images = append(images, catalog.GalleryImage{AssetID: assetID, URL: u})
		}
		attrs[catalog.AttrGalleryImages] = catalog.GalleryAttrValue(images)
	}
	if len(errs) > 0 {
		return errs
	}
	if p.Attributes == nil {
		p.Attributes = map[string]interface{}{}
	}
	for k, v := range attrs {
		p.Attributes[k] = v
	}
	return nil
}
