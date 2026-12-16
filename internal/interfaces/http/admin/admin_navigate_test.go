package admin_test

import (
	"os"
	"regexp"
	"testing"
)

// The admin router is navigateTo. A bare navigate(...) call is a ReferenceError
// that surfaced after a successful save as "navigate is not defined" (attribute
// group, attribute and coupon forms).
func TestAdminJS_NoUndefinedNavigateCalls(t *testing.T) {
	src, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatalf("read admin.js: %v", err)
	}
	bare := regexp.MustCompile(`(^|[^A-Za-z0-9_$.])navigate\(`)
	if loc := bare.FindIndex(src); loc != nil {
		line := 1
		for _, b := range src[:loc[0]] {
			if b == '\n' {
				line++
			}
		}
		t.Errorf("admin.js:%d calls navigate(...); use navigateTo(...)", line)
	}
}
