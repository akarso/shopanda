package i18n_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

func TestMergeSource(t *testing.T) {
	existing := map[string]i18n.Message{
		"Add to cart":  {Text: "Add to bag"}, // edited English stays
		"Gone":         {Text: "Gone"},
		"{count} item": {Plural: map[string]string{"one": "{count} item", "other": "{count} items"}},
		"Now plain":    {Plural: map[string]string{"one": "x", "other": "y"}},
	}
	uses := []i18n.Msgid{
		{ID: "Add to cart", Pos: "a.html:1"},
		{ID: "Add to cart", Pos: "b.html:2"},
		{ID: "{count} item", Plural: true, Pos: "a.html:3"},
		{ID: "{count} review", Plural: true, Pos: "a.html:4"},
		{ID: "Now plain", Pos: "c.go:9"},
		{ID: "New", Pos: "d.js:1"},
	}
	got, changes, err := i18n.MergeSource(uses, existing)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]i18n.Message{
		"Add to cart":    {Text: "Add to bag"},
		"{count} item":   {Plural: map[string]string{"one": "{count} item", "other": "{count} items"}},
		"{count} review": {Plural: map[string]string{"one": "{count} review", "other": "{count} review"}},
		"Now plain":      {Text: "Now plain"},
		"New":            {Text: "New"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("messages = %+v", got)
	}
	if !reflect.DeepEqual(changes.Added, []string{"New", "Now plain", "{count} review"}) ||
		!reflect.DeepEqual(changes.Removed, []string{"Gone"}) ||
		!reflect.DeepEqual(changes.FillPlural, []string{"{count} review"}) {
		t.Fatalf("changes = %+v", changes)
	}

	_, _, err = i18n.MergeSource([]i18n.Msgid{{ID: "Cart", Pos: "a.html:1"}, {ID: "Cart", Plural: true, Pos: "b.html:2"}}, nil)
	if err == nil || !strings.Contains(err.Error(), "a.html:1") || !strings.Contains(err.Error(), "b.html:2") {
		t.Fatalf("conflict err = %v", err)
	}
}
