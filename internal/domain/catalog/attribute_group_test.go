package catalog_test

import (
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

func TestValidateChosenAttributeGroup(t *testing.T) {
	groups := []catalog.AttributeGroup{
		{Code: "basic"},
		{Code: "apparel", PerProduct: true},
	}
	for code, want := range map[string]string{
		"":        "",
		"apparel": "",
		"basic":   `attribute group "basic" is on every product; untick On every product on the group to choose it for a product`,
		"nope":    `attribute group "nope" does not exist`,
	} {
		err := catalog.ValidateChosenAttributeGroup(groups, code)
		if want == "" {
			if err != nil {
				t.Errorf("%q: %v", code, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", code, err, want)
		}
	}
	if err := catalog.ValidateChosenAttributeGroup(nil, "apparel"); err == nil {
		t.Error("no groups: want error")
	}
}
