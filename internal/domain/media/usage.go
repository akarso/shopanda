package media

// AssetUseKind says where a media file is used outside products and
// downloads (PR-1918f3).
type AssetUseKind string

const (
	UseStoreLogo    AssetUseKind = "store_logo"
	UseStoreFavicon AssetUseKind = "store_favicon"
	UseHeroBlock    AssetUseKind = "hero_block"
)

// AssetUse is one place that shows a media file: a store's logo or favicon
// (Name is the store name) or a hero content block (Name is its title).
type AssetUse struct {
	Kind AssetUseKind
	Name string
}
