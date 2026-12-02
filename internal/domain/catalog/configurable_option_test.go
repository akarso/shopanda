package catalog_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

func TestPrepareConfigurableOptions(t *testing.T) {
	got, err := catalog.PrepareConfigurableOptions("prod-1", []catalog.ConfigurableOptionSpec{
		{
			Code:  " color ",
			Label: " Color ",
			Values: []catalog.ConfigurableOptionValueSpec{
				{Code: "red", Label: "Red"},
				{Code: "blue", Label: "Blue"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Code != "color" || got[0].Label != "Color" || got[0].Position != 0 {
		t.Fatalf("option = %+v", got)
	}
	if len(got[0].Values) != 2 || got[0].Values[1].Code != "blue" || got[0].Values[1].Position != 1 {
		t.Fatalf("values = %+v", got[0].Values)
	}

	if _, err := catalog.PrepareConfigurableOptions("prod-1", nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	_, err = catalog.PrepareConfigurableOptions("prod-1", []catalog.ConfigurableOptionSpec{
		{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValueSpec{{Code: "red", Label: "Red"}}},
		{Code: "color", Label: "Again", Values: []catalog.ConfigurableOptionValueSpec{{Code: "red", Label: "Red"}}},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate option code") {
		t.Fatalf("err = %v", err)
	}
	_, err = catalog.PrepareConfigurableOptions("prod-1", []catalog.ConfigurableOptionSpec{
		{Code: "Color", Label: "Color", Values: []catalog.ConfigurableOptionValueSpec{{Code: "red", Label: "Red"}}},
	})
	if err == nil || !strings.Contains(err.Error(), "lowercase") {
		t.Fatalf("err = %v", err)
	}
	_, err = catalog.PrepareConfigurableOptions("prod-1", []catalog.ConfigurableOptionSpec{
		{Code: "color", Label: "Color"},
	})
	if err == nil || !strings.Contains(err.Error(), "at least one value") {
		t.Fatalf("err = %v", err)
	}
	_, err = catalog.PrepareConfigurableOptions("prod-1", []catalog.ConfigurableOptionSpec{
		{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValueSpec{{Code: "red", Label: "Red"}, {Code: "red", Label: "Again"}}},
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate value code") {
		t.Fatalf("err = %v", err)
	}

	tooMany := make([]catalog.ConfigurableOptionSpec, catalog.MaxConfigurableOptions+1)
	for i := range tooMany {
		tooMany[i] = catalog.ConfigurableOptionSpec{
			Code: "opt" + string(rune('a'+i)), Label: "Opt",
			Values: []catalog.ConfigurableOptionValueSpec{{Code: "v", Label: "V"}},
		}
	}
	if _, err := catalog.PrepareConfigurableOptions("prod-1", tooMany); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("options cap err = %v", err)
	}
	values := make([]catalog.ConfigurableOptionValueSpec, catalog.MaxConfigurableOptionValues+1)
	for i := range values {
		values[i] = catalog.ConfigurableOptionValueSpec{Code: "v" + strconv.Itoa(i), Label: "V"}
	}
	if _, err := catalog.PrepareConfigurableOptions("prod-1", []catalog.ConfigurableOptionSpec{
		{Code: "color", Label: "Color", Values: values},
	}); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("values cap err = %v", err)
	}
}

func TestConfigurableOption_ValidateRequiresIDs(t *testing.T) {
	options, err := catalog.PrepareConfigurableOptions("prod-1", []catalog.ConfigurableOptionSpec{
		{Code: "size", Label: "Size", Values: []catalog.ConfigurableOptionValueSpec{{Code: "m", Label: "M"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := options[0].Validate(); err == nil {
		t.Fatal("expected missing id")
	}
	options[0].ID = "opt-1"
	options[0].Values[0].ID = "val-1"
	options[0].Values[0].OptionID = "opt-1"
	if err := options[0].Validate(); err != nil {
		t.Fatal(err)
	}
}
