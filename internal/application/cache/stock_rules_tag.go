package cache

// StockRulesTag marks pages whose output depends on the shop stock rules
// (PR-1982: backorders). A shop stock settings save deletes it.
func StockRulesTag() string { return "fpc:stock-rules" }
