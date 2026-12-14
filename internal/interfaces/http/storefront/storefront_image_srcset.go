package storefront

import (
	"context"
	"strconv"
	"strings"

	mediaApp "github.com/akarso/shopanda/internal/application/media"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

// Image size choice stored next to an attached image (PR-1991): the product
// attribute, category meta key, or hero block config key "image_size".
// Empty or "auto" = srcset of the stored sizes; "full" = the original file;
// a preset name ("small", "medium", "large") = that one stored size, or auto
// when the file has no such size.
const (
	imageSizeKey  = "image_size"
	imageSizeAuto = "auto"
	imageSizeFull = "full"
)

// sizes hints: the rendered width of each image slot in the default theme.
const (
	sizesProductCard  = "(max-width: 900px) 50vw, 300px"
	sizesProductMain  = "(max-width: 900px) 100vw, 660px"
	sizesCategoryTile = "(max-width: 640px) 50vw, 300px"
	sizesHero         = "(max-width: 900px) 100vw, 480px"
)

// imageSource is what one <img> gets: src, and srcset + sizes for auto.
type imageSource struct {
	Src    string
	SrcSet string
	Sizes  string
}

// imageAttachment is an attached image: its URL, media asset id (may be
// empty for a typed URL), and the size choice.
type imageAttachment struct {
	url     string
	assetID string
	size    string
}

func attachmentFromMap(m map[string]interface{}, urlKey string) imageAttachment {
	str := func(key string) string {
		s, _ := m[key].(string)
		return strings.TrimSpace(s)
	}
	return imageAttachment{url: str(urlKey), assetID: str("image_asset_id"), size: str(imageSizeKey)}
}

// pickImageSource applies the size choice. Without stored sizes the
// attachment URL is used as it is.
func pickImageSource(a imageAttachment, r *mediaApp.ImageRenditions, sizes string) imageSource {
	src := imageSource{Src: a.url}
	if r == nil || a.url == "" {
		return src
	}
	choice := strings.ToLower(a.size)
	if choice == imageSizeFull {
		return src
	}
	if choice != "" && choice != imageSizeAuto {
		if u := r.Size(choice); u != "" {
			return imageSource{Src: u}
		}
	}
	if set := imageSrcSet(a.url, r); set != "" {
		src.SrcSet, src.Sizes = set, sizes
	}
	return src
}

// imageSrcSet lists the stored sizes with a known width, then the original.
// An original of unknown width (uploaded before PR-1991) is listed at twice
// the largest size, so wide slots still get it as they did before srcset.
// Equal widths keep the first (smaller) file. Fewer than two candidates give
// no srcset.
func imageSrcSet(originalURL string, r *mediaApp.ImageRenditions) string {
	type candidate struct {
		url   string
		width int
	}
	var list []candidate
	largest := 0
	for _, s := range r.Sizes {
		if s.Width <= 0 || s.URL == "" || s.Width <= largest {
			continue
		}
		if r.Width > 0 && s.Width > r.Width {
			continue // an enlarged copy is never better than the original
		}
		list = append(list, candidate{s.URL, s.Width})
		largest = s.Width
	}
	if len(list) == 0 {
		return ""
	}
	original := r.Width
	if original <= 0 {
		original = 2 * largest
	}
	if original > largest {
		list = append(list, candidate{originalURL, original})
	}
	if len(list) < 2 {
		return ""
	}
	parts := make([]string, 0, len(list))
	for _, c := range list {
		parts = append(parts, srcsetURL(c.url)+" "+strconv.Itoa(c.width)+"w")
	}
	return strings.Join(parts, ", ")
}

// srcsetURL escapes the characters that would split a srcset candidate.
func srcsetURL(u string) string {
	return strings.NewReplacer(" ", "%20", ",", "%2C", "\t", "%09", "\n", "%0A").Replace(u)
}

// lookupRenditions reads the stored sizes of the attachments' assets in one
// call. A missing lookup or an error leaves every image at its URL.
func (h *StorefrontHandler) lookupRenditions(ctx context.Context, attachments []imageAttachment) map[string]mediaApp.ImageRenditions {
	if h.imageRenditions == nil {
		return nil
	}
	ids := make([]string, 0, len(attachments))
	for _, a := range attachments {
		if a.assetID != "" && a.url != "" {
			ids = append(ids, a.assetID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	found, err := h.imageRenditions.ImageRenditions(ctx, ids)
	if err != nil {
		if h.log != nil {
			h.log.Warn("storefront.image_renditions.failed", map[string]interface{}{"error": err.Error()})
		}
		return nil
	}
	return found
}

func renditionsFor(found map[string]mediaApp.ImageRenditions, assetID string) *mediaApp.ImageRenditions {
	if assetID == "" {
		return nil
	}
	r, ok := found[assetID]
	if !ok {
		return nil
	}
	return &r
}

// withCardImages fills src/srcset/sizes on product cards.
func (h *StorefrontHandler) withCardImages(ctx context.Context, cards []StorefrontProductCard) []StorefrontProductCard {
	attachments := make([]imageAttachment, len(cards))
	for i := range cards {
		attachments[i] = cards[i].image
	}
	found := h.lookupRenditions(ctx, attachments)
	for i := range cards {
		applyCardImage(&cards[i], found)
	}
	return cards
}

func applyCardImage(card *StorefrontProductCard, found map[string]mediaApp.ImageRenditions) {
	src := pickImageSource(card.image, renditionsFor(found, card.image.assetID), sizesProductCard)
	card.ImageURL, card.ImageSrcSet, card.ImageSizes = src.Src, src.SrcSet, src.Sizes
}

func productImageAttachment(product *catalog.Product) imageAttachment {
	if product == nil || product.Attributes == nil {
		return imageAttachment{}
	}
	return attachmentFromMap(product.Attributes, "image_url")
}

// withCategoryTileImages fills src/srcset/sizes on the home category tiles.
func (h *StorefrontHandler) withCategoryTileImages(ctx context.Context, items []StorefrontCategoryNavItem) {
	var attachments []imageAttachment
	var collect func([]StorefrontCategoryNavItem)
	collect = func(list []StorefrontCategoryNavItem) {
		for _, item := range list {
			attachments = append(attachments, item.image)
			collect(item.Children)
		}
	}
	collect(items)
	found := h.lookupRenditions(ctx, attachments)
	if found == nil {
		return
	}
	var apply func([]StorefrontCategoryNavItem)
	apply = func(list []StorefrontCategoryNavItem) {
		for i := range list {
			item := &list[i]
			src := pickImageSource(item.image, renditionsFor(found, item.image.assetID), sizesCategoryTile)
			item.ImageURL, item.ImageSrcSet, item.ImageSizes = src.Src, src.SrcSet, src.Sizes
			apply(item.Children)
		}
	}
	apply(items)
}

// withBlockImages fills src/srcset/sizes on hero images and carousel cards.
func (h *StorefrontHandler) withBlockImages(ctx context.Context, blocks []StorefrontContentBlock) {
	var attachments []imageAttachment
	for _, block := range blocks {
		attachments = append(attachments, block.image)
		for _, card := range block.Products {
			attachments = append(attachments, card.image)
		}
	}
	found := h.lookupRenditions(ctx, attachments)
	if found == nil {
		return
	}
	for i := range blocks {
		block := &blocks[i]
		if block.image.url != "" {
			src := pickImageSource(block.image, renditionsFor(found, block.image.assetID), sizesHero)
			block.ImageURL, block.ImageSrcSet, block.ImageSizes = src.Src, src.SrcSet, src.Sizes
		}
		for j := range block.Products {
			applyCardImage(&block.Products[j], found)
		}
	}
}
