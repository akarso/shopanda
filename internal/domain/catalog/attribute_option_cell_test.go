package catalog_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

func cellOpts(cells []catalog.AttributeOptionCell) []catalog.AttributeOption {
	out := make([]catalog.AttributeOption, len(cells))
	for i, c := range cells {
		out[i] = c.Option
	}
	return out
}

func TestParseAttributeOptionsCell_OldCommaFormat(t *testing.T) {
	got, err := catalog.ParseAttributeOptionsCell(" red, blue ,, green ")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []catalog.AttributeOptionCell{{Option: catalog.AttributeOption{Value: "red"}}, {Option: catalog.AttributeOption{Value: "blue"}}, {Option: catalog.AttributeOption{Value: "green"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v", got)
	}
	if got, _ := catalog.ParseAttributeOptionsCell(""); got != nil {
		t.Fatalf("empty = %#v", got)
	}
	if got, _ := catalog.ParseAttributeOptionsCell(`x\,y`); len(got) != 1 || got[0].Option.Value != "x,y" {
		t.Fatalf("a backslash means the new format: %#v", got)
	}
	if got, _ := catalog.ParseAttributeOptionsCell("10:30, 11:00"); len(got) != 2 || got[0].Option.Value != "10:30" {
		t.Fatalf("single colons stay the old format: %#v", got)
	}
}

func TestParseAttributeOptionsCell_Rows(t *testing.T) {
	got, err := catalog.ParseAttributeOptionsCell(" vinyl | books, magazines :: Books and magazines :: pl = Książki = czasopisma ::de-AT=Bücher|| film:: |cd::::pl=Płyta")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []catalog.AttributeOptionCell{
		{Option: catalog.AttributeOption{Value: "vinyl"}},
		{Option: catalog.AttributeOption{Value: "books, magazines", Label: "Books and magazines", Labels: map[string]string{"pl": "Książki = czasopisma", "de-AT": "Bücher"}}, Labeled: true},
		{Option: catalog.AttributeOption{Value: "film"}, Labeled: true},
		{Option: catalog.AttributeOption{Value: "cd", Labels: map[string]string{"pl": "Płyta"}}, Labeled: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}
	one, err := catalog.ParseAttributeOptionsCell("books, magazines|")
	if err != nil || len(one) != 1 || one[0].Option.Value != "books, magazines" || one[0].Labeled {
		t.Fatalf("single value with comma = %#v, %v", one, err)
	}
	esc, err := catalog.ParseAttributeOptionsCell(`a\|b\\c\::d::x\:|e\`)
	if err != nil || len(esc) != 2 || esc[0].Option.Value != `a|b\c::d` || esc[0].Option.Label != "x:" || esc[1].Option.Value != `e\` {
		t.Fatalf("escapes = %#v, %v", esc, err)
	}
}

func TestParseAttributeOptionsCell_Errors(t *testing.T) {
	for raw, want := range map[string]string{
		"::Label|a":           "labels but no value",
		"a::L::pl":            `option "a": "pl" is not language=label`,
		"a::L:: =x":           `"=x" is not language=label`,
		"a::L::pl=x::PL=y":    `option "a" has two labels for "PL"`,
		"ok|b::L::pl=x::pl=y": `two labels for "pl"`,
	} {
		_, err := catalog.ParseAttributeOptionsCell(raw)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", raw, err, want)
		}
	}
}

func TestFormatAttributeOptionsCell_RoundTrip(t *testing.T) {
	cases := [][]catalog.AttributeOption{
		catalog.AttributeOptionsFromValues("red", "blue"),
		catalog.AttributeOptionsFromValues("books, magazines"),
		catalog.AttributeOptionsFromValues("plain"),
		{{Value: "books, magazines", Label: "Books", Labels: map[string]string{"pl": "Książki", "de-AT": "Bücher = gut"}}, {Value: "vinyl"}},
		{{Value: "cd", Labels: map[string]string{"pl": "Płyta"}}},
		{{Value: `a|b`, Label: `x\y`}, {Value: "ends:", Label: ":starts"}, {Value: "a::b:::c", Label: "::"}, {Value: "10:30"}},
		{{Value: `back\`}, {Value: "x,y", Label: "Z"}},
	}
	for _, opts := range cases {
		cell := catalog.FormatAttributeOptionsCell(opts)
		got, err := catalog.ParseAttributeOptionsCell(cell)
		if err != nil {
			t.Fatalf("%q: parse: %v", cell, err)
		}
		if !reflect.DeepEqual(cellOpts(got), opts) {
			t.Fatalf("%q read back as %#v, want %#v", cell, cellOpts(got), opts)
		}
	}
}

func TestFormatAttributeOptionsCell_Text(t *testing.T) {
	cases := map[string][]catalog.AttributeOption{
		"red|blue":          catalog.AttributeOptionsFromValues("red", "blue"),
		"books, magazines|": catalog.AttributeOptionsFromValues("books, magazines"),
		"plain":             catalog.AttributeOptionsFromValues("plain"),
		"":                  nil,
		"v::L::de=D::pl=P":  {{Value: "v", Label: "L", Labels: map[string]string{"pl": "P", "de": "D"}}},
		"v::::pl=P":         {{Value: "v", Labels: map[string]string{"pl": "P"}}},
		`a\|b::x\\y`:        {{Value: "a|b", Label: `x\y`}},
		`ends\:|a\::b:c`:    {{Value: "ends:"}, {Value: "a::b:c"}},
		"x,y::Z":            {{Value: "x,y", Label: "Z"}},
		`x,\\`:              {{Value: `x,\`}},
	}
	for want, opts := range cases {
		if got := catalog.FormatAttributeOptionsCell(opts); got != want {
			t.Errorf("format %#v = %q, want %q", opts, got, want)
		}
	}
}
