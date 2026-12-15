package theme_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/theme"
)

func TestTemplateMsgids(t *testing.T) {
	src := `{{ define "content" }}<button title="{{ t "Add to cart" }}">{{ t "Add to cart" }}</button>
{{ if .Ok }}<p>{{ t "Hello, {name}" "name" .Name }}</p>{{ else }}{{ printf "%s!" (t "Bye") }}{{ end }}
{{ range .Items }}<span>{{ tn "{count} item" .Count }}</span>{{ end }}
{{slot_container "cart.items"}}{{ with .X }}{{ t "In slot" }}{{ end }}{{/slot_container}}
{{ t .Dynamic }}{{ end }}{{ template "layout.html" . }}`
	got, warnings, err := theme.TemplateMsgids("cart.html", src)
	if err != nil {
		t.Fatal(err)
	}
	want := []i18n.Msgid{
		{ID: "Add to cart", Pos: "cart.html:1"},
		{ID: "Add to cart", Pos: "cart.html:1"},
		{ID: "Hello, {name}", Pos: "cart.html:2"},
		{ID: "Bye", Pos: "cart.html:2"},
		{ID: "{count} item", Plural: true, Pos: "cart.html:3"},
		{ID: "In slot", Pos: "cart.html:4"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("msgids:\n%+v\nwant\n%+v", got, want)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "cart.html:5") || !strings.Contains(warnings[0], "not a quoted string") {
		t.Fatalf("warnings = %v", warnings)
	}
	if _, _, err := theme.TemplateMsgids("bad.html", `{{ t "x" `); err == nil || !strings.Contains(err.Error(), "bad.html") {
		t.Fatalf("parse error = %v", err)
	}
}
