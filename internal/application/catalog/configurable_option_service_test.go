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

type stubConfigurableOptionRepo struct {
	catalog.ConfigurableOptionRepository
	stored []catalog.ConfigurableOption
	parent *stubConfigurableOptionRepo
}

func (s *stubConfigurableOptionRepo) ListByProductID(context.Context, string) ([]catalog.ConfigurableOption, error) {
	if s.stored == nil {
		return []catalog.ConfigurableOption{}, nil
	}
	return s.stored, nil
}

func (s *stubConfigurableOptionRepo) CountByProductID(context.Context, string) (int, error) {
	return len(s.stored), nil
}

func (s *stubConfigurableOptionRepo) Replace(_ context.Context, productID string, options []catalog.ConfigurableOption) error {
	s.stored = append([]catalog.ConfigurableOption(nil), options...)
	for _, option := range s.stored {
		if option.ProductID != productID || option.ID == "" {
			return apperror.Validation("incomplete option")
		}
	}
	return nil
}

func (s *stubConfigurableOptionRepo) WithTx(_ *sql.Tx) catalog.ConfigurableOptionRepository {
	if s.parent != nil {
		return s
	}
	child := &stubConfigurableOptionRepo{
		stored: append([]catalog.ConfigurableOption(nil), s.stored...),
		parent: s,
	}
	if sess := bundleTxCurrent.Load(); sess != nil {
		sess.onCommit = append(sess.onCommit, func() {
			s.stored = append([]catalog.ConfigurableOption(nil), child.stored...)
		})
	}
	return child
}

func TestConfigurableOptionService_ReplaceAndList(t *testing.T) {
	products := &stubProductRepo{byID: map[string]*catalog.Product{
		"cfg": {ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusActive},
	}}
	options := &stubConfigurableOptionRepo{}
	svc := catalogApp.NewConfigurableOptionService(products, options, &stubBindingRepo{}, testTxStarter())

	saved, err := svc.Replace(context.Background(), "cfg", []catalog.ConfigurableOptionSpec{
		{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValueSpec{
			{Code: "red", Label: "Red"},
			{Code: "blue", Label: "Blue"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].ID == "" || len(saved[0].Values) != 2 || saved[0].Values[0].OptionID != saved[0].ID {
		t.Fatalf("saved = %+v", saved)
	}
	listed, err := svc.List(context.Background(), "cfg")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Code != "color" || len(listed[0].Values) != 2 {
		t.Fatalf("listed = %+v", listed)
	}

	if _, err := svc.Replace(context.Background(), "cfg", nil); err != nil {
		t.Fatal(err)
	}
	listed, err = svc.List(context.Background(), "cfg")
	if err != nil || len(listed) != 0 {
		t.Fatalf("cleared = %+v err=%v", listed, err)
	}
}

func TestConfigurableOptionService_RejectsNonConfigurable(t *testing.T) {
	products := &stubProductRepo{byID: map[string]*catalog.Product{
		"hat": {ID: "hat", Type: catalog.TypeSimple, Status: catalog.StatusActive},
	}}
	svc := catalogApp.NewConfigurableOptionService(products, &stubConfigurableOptionRepo{}, &stubBindingRepo{}, testTxStarter())
	_, err := svc.Replace(context.Background(), "hat", []catalog.ConfigurableOptionSpec{
		{Code: "color", Label: "Color", Values: []catalog.ConfigurableOptionValueSpec{{Code: "red", Label: "Red"}}},
	})
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "configurable") {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.List(context.Background(), "hat"); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("list err = %v", err)
	}
}

func TestNewConfigurableOptionService_RequiresBindings(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	catalogApp.NewConfigurableOptionService(&stubProductRepo{}, &stubConfigurableOptionRepo{}, nil, testTxStarter())
}
