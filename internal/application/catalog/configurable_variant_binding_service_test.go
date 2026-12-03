package catalog_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type stubBindingRepo struct {
	stored  []catalog.ConfigurableVariantBinding
	parent  *stubBindingRepo
	findErr error
}

func (s *stubBindingRepo) owner() *stubBindingRepo {
	if s.parent != nil {
		return s.parent
	}
	return s
}

func (s *stubBindingRepo) ListByProductID(context.Context, string) ([]catalog.ConfigurableVariantBinding, error) {
	rows := s.owner().stored
	if rows == nil {
		return []catalog.ConfigurableVariantBinding{}, nil
	}
	return append([]catalog.ConfigurableVariantBinding(nil), rows...), nil
}

func (s *stubBindingRepo) CountByProductID(context.Context, string) (int, error) {
	return len(s.owner().stored), nil
}

func (s *stubBindingRepo) FindByProductIDAndCombinationKey(_ context.Context, productID, key string) (string, error) {
	if err := s.owner().findErr; err != nil {
		return "", err
	}
	for _, row := range s.owner().stored {
		if row.ProductID != "" && row.ProductID != productID {
			continue
		}
		got, err := catalog.CombinationKey(row.Selections)
		if err != nil {
			return "", err
		}
		if got == key {
			return row.VariantID, nil
		}
	}
	return "", nil
}

func (s *stubBindingRepo) Replace(_ context.Context, productID string, bindings []catalog.ConfigurableVariantBinding) error {
	s.stored = append([]catalog.ConfigurableVariantBinding(nil), bindings...)
	for _, binding := range s.stored {
		if binding.ProductID != productID || binding.VariantID == "" {
			return apperror.Validation("incomplete binding")
		}
	}
	return nil
}

func (s *stubBindingRepo) WithTx(*sql.Tx) catalog.ConfigurableVariantBindingRepository {
	if s.parent != nil {
		return s
	}
	child := &stubBindingRepo{
		stored: append([]catalog.ConfigurableVariantBinding(nil), s.stored...),
		parent: s,
	}
	if sess := bundleTxCurrent.Load(); sess != nil {
		sess.onCommit = append(sess.onCommit, func() {
			s.stored = append([]catalog.ConfigurableVariantBinding(nil), child.stored...)
		})
	}
	return child
}

type stubBindingVariantRepo struct {
	catalog.VariantRepository
	byID map[string]*catalog.Variant
}

func (s stubBindingVariantRepo) FindByID(_ context.Context, id string) (*catalog.Variant, error) {
	if s.byID == nil {
		return nil, nil
	}
	return s.byID[id], nil
}

func (s stubBindingVariantRepo) WithTx(*sql.Tx) catalog.VariantRepository { return s }

func TestConfigurableVariantBindingService_ReplaceResolveAndRefuse(t *testing.T) {
	products := &stubProductRepo{byID: map[string]*catalog.Product{
		"cfg": {ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusActive},
	}}
	options := &stubConfigurableOptionRepo{stored: []catalog.ConfigurableOption{{
		ID: "opt", ProductID: "cfg", Code: "color", Label: "Color",
		Values: []catalog.ConfigurableOptionValue{
			{ID: "val", OptionID: "opt", Code: "red", Label: "Red"},
			{ID: "val-blue", OptionID: "opt", Code: "blue", Label: "Blue"},
		},
	}}}
	bindings := &stubBindingRepo{}
	variants := stubBindingVariantRepo{byID: map[string]*catalog.Variant{
		"v-red":  {ID: "v-red", ProductID: "cfg", SKU: "RED"},
		"v-blue": {ID: "v-blue", ProductID: "cfg", SKU: "BLUE"},
	}}
	svc := catalogApp.NewConfigurableVariantBindingService(products, variants, options, bindings, testTxStarter())

	saved, err := svc.Replace(context.Background(), "cfg", []catalog.ConfigurableVariantBinding{{
		VariantID:  "v-red",
		Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].VariantID != "v-red" {
		t.Fatalf("saved = %+v", saved)
	}
	got, err := svc.Resolve(context.Background(), "cfg", []catalog.ConfigurableSelection{
		{OptionCode: "color", ValueCode: "red"},
	})
	if err != nil || got != "v-red" {
		t.Fatalf("resolve = %q %v", got, err)
	}
	if _, err := svc.Resolve(context.Background(), "cfg", []catalog.ConfigurableSelection{
		{OptionCode: "color", ValueCode: "blue"},
	}); !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "not available") {
		t.Fatalf("missing combination = %v", err)
	}
	if _, err := svc.Replace(context.Background(), "cfg", []catalog.ConfigurableVariantBinding{
		{VariantID: "v-red", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}}},
		{VariantID: "v-blue", Selections: []catalog.ConfigurableSelection{{OptionCode: "color", ValueCode: "red"}}},
	}); !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "share a combination") {
		t.Fatalf("shared combination = %v", err)
	}

	optionSvc := catalogApp.NewConfigurableOptionService(products, options, bindings, testTxStarter())
	_, err = optionSvc.Replace(context.Background(), "cfg", []catalog.ConfigurableOptionSpec{
		{Code: "size", Label: "Size", Values: []catalog.ConfigurableOptionValueSpec{{Code: "m", Label: "M"}}},
	})
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "remove variant bindings") {
		t.Fatalf("option replace = %v", err)
	}
}
