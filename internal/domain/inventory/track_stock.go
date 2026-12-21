package inventory

// ConfigKeyTrackStock is the shop default for counting stock (PR-1982b):
// "on" or "off". Missing means on.
const ConfigKeyTrackStock = "inventory.track_stock"

// TrackStockMode is a product's stock tracking choice (PR-1982b). The empty
// value follows the shop setting.
type TrackStockMode string

const (
	TrackStockInherit TrackStockMode = ""
	TrackStockOn      TrackStockMode = "on"
	TrackStockOff     TrackStockMode = "off"
)

// IsValid reports whether m is a known mode (empty = inherit is valid).
func (m TrackStockMode) IsValid() bool {
	switch m {
	case TrackStockInherit, TrackStockOn, TrackStockOff:
		return true
	}
	return false
}

// UntrackedSellable is the quantity an untracked product can sell
// (BackorderPolicy.Sellable): no cart line reaches it, and it stays far
// from INT overflow.
const UntrackedSellable = -UnlimitedBackorderFloor

// ResolveTrackStock applies the product choice over the shop choice.
func ResolveTrackStock(shopTracks bool, p ProductStockSettings) bool {
	switch p.TrackStock {
	case TrackStockOn:
		return true
	case TrackStockOff:
		return false
	}
	return shopTracks
}
