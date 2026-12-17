package media

// AssetUseKind says where a media file is used, other than as a product
// image or a download (PR-1918f3).
type AssetUseKind string

const (
	UseStoreLogo    AssetUseKind = "store_logo"
	UseStoreFavicon AssetUseKind = "store_favicon"
	UseHeroBlock    AssetUseKind = "hero_block"
	// UseProductDocument: listed in a product's documents (PR-1962c2).
	UseProductDocument AssetUseKind = "product_document"
)

// AssetUse is one place that shows a media file: a store's logo or favicon
// (Name is the store name), a hero content block (Name is its title) or a
// product's documents (Name is "Name (slug)").
type AssetUse struct {
	Kind AssetUseKind
	Name string
}

// PublicDocument is a public PDF of the media library, as a product page
// links it (PR-1962c2).
type PublicDocument struct {
	ID       string
	Filename string
	URL      string
	Size     int64
}
