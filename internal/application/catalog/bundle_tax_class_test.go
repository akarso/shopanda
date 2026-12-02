package catalog_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

func TestRequiredComponentTypes(t *testing.T) {
	required, err := catalog.NewBundleComponent("kit", "file", 1)
	if err != nil {
		t.Fatal(err)
	}
	optional, err := catalog.NewBundleComponent("kit", "shirt", 1)
	if err != nil {
		t.Fatal(err)
	}
	optional.Required = false
	products := &stubProductRepo{byID: map[string]*catalog.Product{
		"kit":   {ID: "kit", Type: catalog.TypeBundle, Status: catalog.StatusActive},
		"file":  {ID: "file", Type: catalog.TypeDownloadable, Status: catalog.StatusActive},
		"shirt": {ID: "shirt", Type: catalog.TypeSimple, Status: catalog.StatusActive},
	}}
	components := &stubBundleComponentRepo{list: []catalog.BundleComponent{*required, *optional}}

	got, err := catalogApp.RequiredComponentTypes(context.Background(), products, components, "kit")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != catalog.TypeDownloadable {
		t.Fatalf("types = %v, want one downloadable (optional simple omitted)", got)
	}

	missing := &stubBundleComponentRepo{list: []catalog.BundleComponent{*required}}
	products.byID = map[string]*catalog.Product{"kit": {ID: "kit", Type: catalog.TypeBundle, Status: catalog.StatusActive}}
	_, err = catalogApp.RequiredComponentTypes(context.Background(), products, missing, "kit")
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("missing component = %v, want validation", err)
	}

	empty, err := catalogApp.RequiredComponentTypes(context.Background(), products, &stubBundleComponentRepo{}, "kit")
	if err != nil {
		t.Fatal(err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty required = %#v, want non-nil empty", empty)
	}

	onlyOptional, err := catalog.NewBundleComponent("kit", "file", 1)
	if err != nil {
		t.Fatal(err)
	}
	onlyOptional.Required = false
	products.byID["file"] = &catalog.Product{ID: "file", Type: catalog.TypeDownloadable, Status: catalog.StatusActive}
	_, err = catalogApp.RequiredComponentTypes(context.Background(), products, &stubBundleComponentRepo{list: []catalog.BundleComponent{*onlyOptional}}, "kit")
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "optional downloadable") {
		t.Fatalf("only-optional downloadable = %v", err)
	}

	optionalShirt, err := catalog.NewBundleComponent("kit", "shirt", 1)
	if err != nil {
		t.Fatal(err)
	}
	optionalShirt.Required = false
	products.byID["shirt"] = &catalog.Product{ID: "shirt", Type: catalog.TypeSimple, Status: catalog.StatusActive}
	got, err = catalogApp.RequiredComponentTypes(context.Background(), products, &stubBundleComponentRepo{list: []catalog.BundleComponent{*optionalShirt}}, "kit")
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("only-optional physical = %#v, %v", got, err)
	}

	dangling, err := catalog.NewBundleComponent("kit", "gone", 1)
	if err != nil {
		t.Fatal(err)
	}
	dangling.Required = false
	_, err = catalogApp.RequiredComponentTypes(context.Background(), products, &stubBundleComponentRepo{list: []catalog.BundleComponent{*dangling}}, "kit")
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("missing optional component = %v", err)
	}

	inactive := &catalog.Product{ID: "file", Type: catalog.TypeDownloadable, Status: catalog.StatusDraft}
	products.byID["file"] = inactive
	reqFile, err := catalog.NewBundleComponent("kit", "file", 1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = catalogApp.RequiredComponentTypes(context.Background(), products, &stubBundleComponentRepo{list: []catalog.BundleComponent{*reqFile}}, "kit")
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "is not active") {
		t.Fatalf("inactive component = %v", err)
	}
	_, err = catalogApp.RequiredComponentTypes(catalog.WithIncludeNonActiveProducts(context.Background()), products, &stubBundleComponentRepo{list: []catalog.BundleComponent{*reqFile}}, "kit")
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "is not active") {
		t.Fatalf("inactive component with include-non-active = %v", err)
	}

	products.byID["child"] = &catalog.Product{ID: "child", Type: catalog.TypeBundle, Status: catalog.StatusActive}
	child, err := catalog.NewBundleComponent("kit", "child", 1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = catalogApp.RequiredComponentTypes(context.Background(), products, &stubBundleComponentRepo{list: []catalog.BundleComponent{*child}}, "kit")
	if !apperror.Is(err, apperror.CodeValidation) || !errors.Is(err, catalog.ErrBundleTaxTypeNotLeaf) {
		t.Fatalf("nested bundle = %v", err)
	}

	_, err = catalogApp.RequiredComponentTypes(context.Background(), products, &stubBundleComponentRepo{listErr: errors.New("list down")}, "kit")
	if err == nil || apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("list error = %v, want a non-validation error", err)
	}
}
