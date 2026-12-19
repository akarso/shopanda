package importer_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

func storedGroups(t *testing.T, repo *mockConfigRepoForAttrImport) map[string]catalog.AttributeGroup {
	t.Helper()
	raw, err := json.Marshal(repo.store["catalog.attribute_groups"])
	if err != nil {
		t.Fatal(err)
	}
	var groups []catalog.AttributeGroup
	if err := json.Unmarshal(raw, &groups); err != nil {
		t.Fatal(err)
	}
	out := map[string]catalog.AttributeGroup{}
	for _, g := range groups {
		out[g.Code] = g
	}
	return out
}

// PR-2133: group_hidden sets the group's "Hide on product form" flag. A
// missing column or a blank cell keeps the stored flag (a new group is shown).
func TestAttrImport_GroupHidden(t *testing.T) {
	stored := func() *mockConfigRepoForAttrImport {
		repo := newMockConfigRepoForAttrImport()
		// JSONB shape, as read back from Postgres.
		repo.store["catalog.attribute_groups"] = []interface{}{
			map[string]interface{}{"Code": "physical", "Label": "Physical", "Attributes": []interface{}{"ean"}, "Hidden": true},
			map[string]interface{}{"Code": "apparel", "Label": "Apparel", "Attributes": []interface{}{"size"}, "Hidden": false},
		}
		return repo
	}
	for name, tc := range map[string]struct {
		csv  string
		want map[string]bool
	}{
		"no column keeps stored": {
			"code,label,type,group\nean,EAN,text,physical\nsize,Size,text,apparel\ncolor,Color,text,basic\n",
			map[string]bool{"physical": true, "apparel": false, "basic": false},
		},
		"blank keeps stored": {
			"code,label,type,group,group_hidden\nean,EAN,text,physical,\nsize,Size,text,apparel,\n",
			map[string]bool{"physical": true, "apparel": false},
		},
		"set values win": {
			"code,label,type,group,group_hidden\nean,EAN,text,physical,false\nsize,Size,text,apparel,true\ncolor,Color,text,basic,true\n",
			map[string]bool{"physical": false, "apparel": true, "basic": true},
		},
		"one set cell sets the group": {
			"code,label,type,group,group_hidden\nean,EAN,text,physical,\nweight,Weight,text,physical,false\n",
			map[string]bool{"physical": false},
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo := stored()
			res, err := importer.NewAttributeImporter(repo).Import(context.Background(), strings.NewReader(tc.csv))
			if err != nil || len(res.Errors) > 0 {
				t.Fatalf("Import: %+v %v", res, err)
			}
			groups := storedGroups(t, repo)
			for code, hidden := range tc.want {
				if g, ok := groups[code]; !ok || g.Hidden != hidden {
					t.Errorf("group %s = %+v (found %v), want hidden %v", code, g, ok, hidden)
				}
			}
		})
	}
}

func TestAttrImport_GroupHiddenConflictAndInvalid(t *testing.T) {
	for name, tc := range map[string]struct{ csv, want string }{
		"conflict": {"code,label,type,group,group_hidden\nean,EAN,text,physical,true\nweight,Weight,text,physical,false\n", `group "physical": conflicting group_hidden values`},
		"invalid":  {"code,label,type,group,group_hidden\nean,EAN,text,physical,maybe\n", `line 2: invalid group_hidden "maybe"`},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := importer.NewAttributeImporter(newMockConfigRepoForAttrImport()).Import(context.Background(), strings.NewReader(tc.csv))
			if err != nil {
				t.Fatalf("Import: %v", err)
			}
			if !strings.Contains(strings.Join(res.Errors, "\n"), tc.want) {
				t.Fatalf("errors = %v, want %q", res.Errors, tc.want)
			}
		})
	}
}

// PR-2157: the file has no per-product column; each stored group keeps its
// PerProduct choice, and a group new in the file is on every product.
func TestAttrImport_GroupPerProductKept(t *testing.T) {
	repo := newMockConfigRepoForAttrImport()
	repo.store["catalog.attribute_groups"] = []interface{}{
		map[string]interface{}{"Code": "apparel", "Label": "Apparel", "Attributes": []interface{}{"size"}, "PerProduct": true},
		map[string]interface{}{"Code": "basic", "Label": "Basic", "Attributes": []interface{}{"ean"}},
	}
	csv := "code,label,type,group,group_hidden\nsize,Size,text,apparel,true\nean,EAN,text,basic,\ncolor,Color,text,paint,\n"
	res, err := importer.NewAttributeImporter(repo).Import(context.Background(), strings.NewReader(csv))
	if err != nil || len(res.Errors) > 0 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	groups := storedGroups(t, repo)
	for code, want := range map[string]bool{"apparel": true, "basic": false, "paint": false} {
		if g, ok := groups[code]; !ok || g.PerProduct != want {
			t.Errorf("group %s = %+v (found %v), want per product %v", code, g, ok, want)
		}
	}
	if !groups["apparel"].Hidden {
		t.Error("group_hidden still applies next to the kept per-product choice")
	}
}
