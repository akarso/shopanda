package cache

import "time"

// SetCountTimeout shortens the count timeout for a test.
func SetCountTimeout(d time.Duration) func() {
	old := countTimeout
	countTimeout = d
	return func() { countTimeout = old }
}
