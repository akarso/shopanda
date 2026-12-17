package cache

import "strings"

// Picker names the admin lookup that supplies a catalog entry's id
// (PR-1906c). The admin form shows it; the catalog does not list ids.
type Picker string

const (
	PickerProduct      Picker = "product"
	PickerCategory     Picker = "category"
	PickerPage         Picker = "page"
	PickerContentBlock Picker = "content_block"
	PickerStore        Picker = "store"
	PickerLanguage     Picker = "language"
)

// CatalogEntry is one tag family or key prefix the core writes. A fixed
// entry has Value; one built from an id has Picker, and its value is
// Prefix + id + Suffix (the id lower-cased when LowerCaseID).
type CatalogEntry struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Value       string `json:"value,omitempty"`
	Prefix      string `json:"prefix,omitempty"`
	Suffix      string `json:"suffix,omitempty"`
	Picker      Picker `json:"picker,omitempty"`
	LowerCaseID bool   `json:"lower_case_id,omitempty"`
}

// Build returns the tag or prefix for id ("" for an empty id); a fixed
// entry ignores id.
func (e CatalogEntry) Build(id string) string {
	if e.Picker == "" {
		return e.Value
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if e.LowerCaseID {
		id = strings.ToLower(id)
	}
	return e.Prefix + id + e.Suffix
}

// Catalog is what Clear by tag or prefix can pick from.
type Catalog struct {
	Tags     []CatalogEntry `json:"tags"`
	Prefixes []CatalogEntry `json:"prefixes"`
}

// lockoutKeyPrefix is the sign-in lockout counters' key prefix
// (application/auth lockoutCachePrefix; TestCatalogPrefixes checks it).
const lockoutKeyPrefix = "auth:lockout:"

// ClearCatalog lists the tag families and key prefixes the core writes,
// with a merchant label each. A plugin's own tags and keys are cleared
// with Other value (free text).
func ClearCatalog() Catalog {
	return Catalog{
		Tags: []CatalogEntry{
			{Code: "product", Label: "Product", Description: "Pages showing one product: its page, and listings and blocks that show it.", Prefix: "product:", Picker: PickerProduct},
			{Code: "category", Label: "Category", Description: "Pages showing one category.", Prefix: "category:", Picker: PickerCategory},
			{Code: "page", Label: "Content page", Description: "One content page.", Prefix: "page:", Picker: PickerPage},
			{Code: "cms", Label: "Content block", Description: "Pages showing one content block.", Prefix: "cms:", Picker: PickerContentBlock},
			{Code: "branding", Label: "Site identity", Description: "Pages showing a store's title, tagline, logo or favicon.", Prefix: "branding:", Picker: PickerStore},
			{Code: "identity", Label: "Store details", Description: "Pages showing a store's legal name, address, phone, tax IDs, email or hours.", Prefix: "identity:", Picker: PickerStore},
			{Code: "lang", Label: "Language", Description: "Pages in one language, and in its regional variants (pl also clears pl-PL).", Prefix: "lang:", Picker: PickerLanguage, LowerCaseID: true},
			{Code: "listing", Label: "Listings and search", Description: "Category listings and search results.", Value: ListingTag()},
			{Code: "navigation", Label: "Category menu", Description: "Pages showing the category menu.", Value: NavigationTag()},
			{Code: "header", Label: "Header menu", Description: "Pages showing the header menu.", Value: HeaderMenuTag()},
			{Code: "footer", Label: "Footer menu", Description: "Pages showing the footer menu.", Value: FooterMenuTag()},
			{Code: "recommendations", Label: "Recommendations", Description: "Product pages with similar or related products.", Value: RecommendationsTag()},
			{Code: "tax_display", Label: "Tax display", Description: "Product pages whose prices depend on the tax settings.", Value: TaxDisplayTag()},
			{Code: "stock_rules", Label: "Stock rules", Description: "Pages whose content depends on the stock rules (backorders, zero stock).", Value: StockRulesTag()},
		},
		Prefixes: []CatalogEntry{
			{Code: "pages", Label: "Full pages", Description: "Every stored shop page, in every store and language.", Value: fpcKeyPrefix},
			{Code: "product", Label: "Product entries", Description: "Entries a plugin stored for one product.", Prefix: "product:", Suffix: ":", Picker: PickerProduct},
			{Code: "lockout", Label: "Sign-in lockouts", Description: "Failed sign-in counters: clearing them unlocks every locked account and email.", Value: lockoutKeyPrefix},
		},
	}
}
