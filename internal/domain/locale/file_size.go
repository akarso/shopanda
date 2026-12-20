package locale

// FileSize formats a file size for shoppers with the locale's separators
// (PR-1962c2): whole KB below 1 MB, at least 1 KB, else MB with one
// decimal: "245 KB", "1.2 MB", "1,2 MB" (pl), with a no-break space before
// the unit. 1 KB is 1024 bytes.
func (f Formatter) FileSize(bytes int64) string {
	const kb, mb = 1024, 1024 * 1024
	if n := roundDiv(bytes, kb); n < kb {
		if n == 0 {
			n = 1
		}
		return f.decimal(n, 0) + unitSeparator + "KB"
	}
	return f.decimal(roundDiv(bytes*10, mb), 1) + unitSeparator + "MB"
}
