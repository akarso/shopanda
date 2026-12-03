package catalog_test

import (
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

func TestCombinationKey_SortsAndRejectsDuplicates(t *testing.T) {
	key, err := catalog.CombinationKey([]catalog.ConfigurableSelection{
		{OptionCode: "size", ValueCode: "m"},
		{OptionCode: "color", ValueCode: "red"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if key != "color=red\nsize=m" {
		t.Fatalf("key = %q", key)
	}
	if _, err := catalog.CombinationKey([]catalog.ConfigurableSelection{
		{OptionCode: "color", ValueCode: "red"},
		{OptionCode: "color", ValueCode: "blue"},
	}); err == nil || !strings.Contains(err.Error(), "repeated") {
		t.Fatalf("duplicate = %v", err)
	}
	if _, err := catalog.CombinationKey(nil); err == nil || !strings.Contains(err.Error(), "choose each option") {
		t.Fatalf("empty = %v", err)
	}
}

func TestValidateBindingSelections(t *testing.T) {
	options := []catalog.ConfigurableOption{{
		Code: "color",
		Values: []catalog.ConfigurableOptionValue{
			{Code: "red"},
			{Code: "blue"},
		},
	}}
	if err := catalog.ValidateBindingSelections(options, []catalog.ConfigurableSelection{
		{OptionCode: "color", ValueCode: "red"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.ValidateBindingSelections(options, []catalog.ConfigurableSelection{
		{OptionCode: "color", ValueCode: "green"},
	}); err == nil {
		t.Fatal("expected unknown value")
	}
}

func TestRejectBoundOptionChange(t *testing.T) {
	bindings := []catalog.ConfigurableVariantBinding{{
		VariantID: "v1",
		Selections: []catalog.ConfigurableSelection{
			{OptionCode: "color", ValueCode: "red"},
		},
	}}
	same := []catalog.ConfigurableOption{{
		Code:   "color",
		Label:  "Colour",
		Values: []catalog.ConfigurableOptionValue{{Code: "red", Label: "Red"}, {Code: "blue", Label: "Blue"}},
	}}
	if err := catalog.RejectBoundOptionChange(bindings, same); err != nil {
		t.Fatal(err)
	}
	renamed := []catalog.ConfigurableOption{{
		Code:   "colour",
		Values: []catalog.ConfigurableOptionValue{{Code: "red"}},
	}}
	if err := catalog.RejectBoundOptionChange(bindings, renamed); err == nil {
		t.Fatal("expected rename to be refused")
	}
	droppedValue := []catalog.ConfigurableOption{{
		Code:   "color",
		Values: []catalog.ConfigurableOptionValue{{Code: "blue"}},
	}}
	if err := catalog.RejectBoundOptionChange(bindings, droppedValue); err == nil || !strings.Contains(err.Error(), "bound to a variant") {
		t.Fatalf("dropped value = %v", err)
	}
	if err := catalog.RejectBoundOptionChange(nil, renamed); err != nil {
		t.Fatal(err)
	}
	t.Run("add option", func(t *testing.T) {
		addedOption := []catalog.ConfigurableOption{
			{Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}}},
			{Code: "size", Values: []catalog.ConfigurableOptionValue{{Code: "m"}}},
		}
		if err := catalog.RejectBoundOptionChange(bindings, addedOption); err == nil || !strings.Contains(err.Error(), "remove variant bindings") {
			t.Fatalf("add option = %v", err)
		}
	})
	t.Run("clear options", func(t *testing.T) {
		if err := catalog.RejectBoundOptionChange(bindings, nil); err == nil || !strings.Contains(err.Error(), "remove variant bindings") {
			t.Fatalf("clear = %v", err)
		}
	})
}
