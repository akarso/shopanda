package pluginsdk

import "time"

// SetMethodCallTimeoutForTest shortens the plugin callback limit; call the returned func to restore.
func SetMethodCallTimeoutForTest(d time.Duration) func() {
	old := methodCallTimeout
	methodCallTimeout = d
	return func() { methodCallTimeout = old }
}

// TruncateStackForTest exposes the panic stack cutter.
func TruncateStackForTest(b []byte) string { return truncateStack(b) }
