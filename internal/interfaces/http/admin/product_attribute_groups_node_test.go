package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1993: attribute group sections on the product form.
func TestProductAttributeGroups_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product attribute group tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "product_attribute_groups_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test product_attribute_groups_test.js: %v\n%s", err, out)
	}
}

func TestProductAttributeGroups_ProductFormWiring(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	modPos := strings.Index(string(index), `src="/admin/product_attribute_groups.js"`)
	adminPos := strings.Index(string(index), `src="/admin/admin.js"`)
	if modPos < 0 || modPos > adminPos {
		t.Fatal("index.html must load product_attribute_groups.js before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	body := string(js)
	if !strings.Contains(body, "html += renderProductSchemaFields(schema.fields, product, translations, !!productID);") {
		t.Fatal("product form must render schema fields through renderProductSchemaFields")
	}
	start := strings.Index(body, "function renderSchemaField(")
	if start < 0 {
		t.Fatal("admin.js must define renderSchemaField")
	}
	end := strings.Index(body[start:], "\n    function ")
	if !strings.Contains(body[start:start+end], "productAttributeSelectNeedsEmptyOption(field)") {
		t.Fatal("renderSchemaField must offer an empty option on optional attribute selects")
	}
}

// PR-2157: the product page reads the product's group, renders the select
// in its own section, binds it and sends it; the group editor sets "On
// every product" and the group list shows it.
func TestProductAttributeGroups_ChosenGroupWiring(t *testing.T) {
	js := readAdminDist(t, "admin.js")
	fn := func(name string) string {
		start := strings.Index(js, "function "+name+"(")
		if start < 0 {
			t.Fatalf("admin.js must define %s", name)
		}
		return js[start : start+strings.Index(js[start:], "\n    function ")]
	}
	for name, wants := range map[string][]string{
		"normalizeProduct": {`attribute_group: String(pick(raw, "attribute_group", "AttributeGroup") || ""),`},
		"renderProductSchemaFields": {
			"attributeGroup: function (groupFields) {",
			`var select = groupsAPI.selectHTML(groupsAPI.perProductGroups(groupFields), product ? product.attribute_group : "");`,
			"return select + groupsAPI.fieldsHTML(groupFields, render);",
		},
		"collectProductPayload": {"groupsAPI.appendPayload(form, payload);"},
		"renderProductForm":     {"attributeGroupsAPI.bindSelect(form);"},
		"renderAttributeGroupEveryProductField": {
			"var checked = group && group.per_product ? '' : ' checked';",
			`<input type="checkbox" name="every_product"' + checked + '> On every product`,
		},
		"renderAttributeGroupForm": {
			"renderAttributeGroupEveryProductField(group) +",
			"per_product: !!(form.elements.every_product && !form.elements.every_product.checked)",
		},
	} {
		body := fn(name)
		for _, want := range wants {
			if !strings.Contains(body, want) {
				t.Errorf("%s missing %q", name, want)
			}
		}
	}
	for _, want := range []string{
		"<th>Attributes</th><th>Shown on</th>",
		"emptyStateCell(4, \"No groups defined.\")",
		"(group.per_product ? 'Products that choose it' : 'Every product')",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("attribute group list missing %q", want)
		}
	}
}
