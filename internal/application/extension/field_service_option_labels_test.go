package extension_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
)

type stubOptionLanguages struct {
	langs []string
	err   error
	calls int
}

func (s *stubOptionLanguages) Languages(context.Context) ([]string, error) {
	s.calls++
	return s.langs, s.err
}

func enumServiceDef(labels map[string]domainext.OptionLabel, options ...string) domainext.FieldDef {
	return domainext.FieldDef{
		Code:        "acme.gift.wrap",
		Label:       "Wrap",
		Type:        domainext.FieldTypeEnum,
		Scope:       domainext.TargetCartItem,
		StorageMode: domainext.StorageStored,
		Validation:  domainext.Validation{Options: options, OptionLabels: labels},
	}
}

func newLabelService(langs *stubOptionLanguages) (*extensionapp.FieldService, *memFieldRepo) {
	repo := newMemFieldRepo()
	svc := extensionapp.NewFieldService(extensionapp.NewRegistry(), repo)
	if langs != nil {
		svc = svc.WithLanguages(langs)
	}
	return svc, repo
}

func wantValidation(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !domainext.IsValidationError(err) || !strings.Contains(err.Error(), part) {
		t.Fatalf("err = %v, want validation containing %q", err, part)
	}
}

func TestFieldService_EnumDuplicateValuesRefused(t *testing.T) {
	svc, repo := newLabelService(nil)
	_, err := svc.Create(context.Background(), enumServiceDef(nil, "red", "red"))
	wantValidation(t, err, "acme.gift.wrap")
	if len(repo.fields) != 0 {
		t.Fatalf("stored = %+v", repo.fields)
	}
}

func TestFieldService_EnumLongLabelRefused(t *testing.T) {
	svc, _ := newLabelService(nil)
	long := strings.Repeat("ą", 201)
	_, err := svc.Create(context.Background(), enumServiceDef(map[string]domainext.OptionLabel{"red": {Label: long}}, "red"))
	wantValidation(t, err, "acme.gift.wrap")
}

func TestFieldService_NonEnumSkipsOptionChecks(t *testing.T) {
	langs := &stubOptionLanguages{err: errors.New("down")}
	svc, _ := newLabelService(langs)
	def := serviceFieldDef("acme.plain.field")
	def.Validation.Options = []string{"a", "a"}
	if _, err := svc.Create(context.Background(), def); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if langs.calls != 0 {
		t.Fatalf("languages read %d times for a string field", langs.calls)
	}
}

func TestFieldService_EnumLabelLanguagesResolved(t *testing.T) {
	langs := &stubOptionLanguages{langs: []string{"pl", "en"}}
	svc, repo := newLabelService(langs)
	field, err := svc.Create(context.Background(), enumServiceDef(map[string]domainext.OptionLabel{
		"red": {Label: "Red", Labels: map[string]string{"PL": "Czerwony"}},
	}, "red", "none"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	want := map[string]domainext.OptionLabel{"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}}}
	if !reflect.DeepEqual(field.Validation.OptionLabels, want) {
		t.Fatalf("returned = %#v", field.Validation.OptionLabels)
	}
	if !reflect.DeepEqual(repo.fields["acme.gift.wrap"].Validation.OptionLabels, want) {
		t.Fatalf("stored = %#v", repo.fields["acme.gift.wrap"].Validation.OptionLabels)
	}
	got, err := svc.Get("acme.gift.wrap", false)
	if err != nil || got.Validation.OptionText("red", "pl") != "Czerwony" {
		t.Fatalf("registry = %+v, %v", got.Validation, err)
	}
}

func TestFieldService_EnumUnknownLanguageRefused(t *testing.T) {
	svc, repo := newLabelService(&stubOptionLanguages{langs: []string{"pl"}})
	_, err := svc.Create(context.Background(), enumServiceDef(map[string]domainext.OptionLabel{
		"red": {Labels: map[string]string{"de": "Rot"}},
	}, "red"))
	wantValidation(t, err, "de")
	if len(repo.fields) != 0 {
		t.Fatalf("stored = %+v", repo.fields)
	}
}

func TestFieldService_EnumLanguagesNotReadWithoutLabels(t *testing.T) {
	langs := &stubOptionLanguages{err: errors.New("down")}
	svc, _ := newLabelService(langs)
	if _, err := svc.Create(context.Background(), enumServiceDef(map[string]domainext.OptionLabel{"red": {Label: "Red"}}, "red")); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if langs.calls != 0 {
		t.Fatalf("languages read %d times", langs.calls)
	}
}

func TestFieldService_EnumLanguagesErrorFailsSave(t *testing.T) {
	svc, repo := newLabelService(&stubOptionLanguages{err: errors.New("down")})
	_, err := svc.Create(context.Background(), enumServiceDef(map[string]domainext.OptionLabel{
		"red": {Labels: map[string]string{"pl": "Czerwony"}},
	}, "red"))
	if err == nil || domainext.IsValidationError(err) || !strings.Contains(err.Error(), "down") {
		t.Fatalf("err = %v", err)
	}
	if len(repo.fields) != 0 {
		t.Fatalf("stored = %+v", repo.fields)
	}
}

func TestFieldService_EnumUpdateKeepsDroppedLanguage(t *testing.T) {
	langs := &stubOptionLanguages{langs: []string{"pl", "de"}}
	svc, _ := newLabelService(langs)
	labels := map[string]domainext.OptionLabel{"red": {Labels: map[string]string{"pl": "Czerwony", "de": "Rot"}}}
	if _, err := svc.Create(context.Background(), enumServiceDef(labels, "red")); err != nil {
		t.Fatalf("Create: %v", err)
	}
	langs.langs = []string{"pl"}
	updated, err := svc.Update(context.Background(), "acme.gift.wrap", enumServiceDef(map[string]domainext.OptionLabel{
		"red": {Labels: map[string]string{"pl": "Czerwień", "DE": "Rot!"}},
	}, "red"))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	want := map[string]string{"pl": "Czerwień", "de": "Rot!"}
	if got := updated.Validation.OptionLabels["red"].Labels; !reflect.DeepEqual(got, want) {
		t.Fatalf("labels = %#v, want %#v", got, want)
	}
	// A dropped language is only kept for the value that had it.
	_, err = svc.Update(context.Background(), "acme.gift.wrap", enumServiceDef(map[string]domainext.OptionLabel{
		"gold": {Labels: map[string]string{"de": "Gold"}},
	}, "red", "gold"))
	wantValidation(t, err, "de")
}

func TestFieldService_EnumUpdateUsesStoredWhenRegistryMissing(t *testing.T) {
	langs := &stubOptionLanguages{langs: []string{"pl", "de"}}
	svc, repo := newLabelService(langs)
	labels := map[string]domainext.OptionLabel{"red": {Labels: map[string]string{"de": "Rot"}}}
	created, err := svc.Create(context.Background(), enumServiceDef(labels, "red"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	svc2 := extensionapp.NewFieldService(extensionapp.NewRegistry(), repo).WithLanguages(&stubOptionLanguages{langs: []string{"pl"}})
	updated, err := svc2.Update(context.Background(), created.Code, enumServiceDef(labels, "red"))
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got := updated.Validation.OptionText("red", "de"); got != "Rot" {
		t.Fatalf("de label = %q", got)
	}
}

func TestFieldService_PluginRegistrationSkipsOptionChecks(t *testing.T) {
	reg := extensionapp.NewRegistry()
	if err := reg.Register(enumServiceDef(map[string]domainext.OptionLabel{
		"red": {Labels: map[string]string{"xx": "?"}},
	}, "red", "red")); err != nil {
		t.Fatalf("Register: %v", err)
	}
}

func TestFieldService_Languages(t *testing.T) {
	svc, _ := newLabelService(nil)
	got, err := svc.Languages(context.Background())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no source = %#v, %v", got, err)
	}
	svc, _ = newLabelService(&stubOptionLanguages{})
	got, err = svc.Languages(context.Background())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("nil list = %#v, %v", got, err)
	}
	svc, _ = newLabelService(&stubOptionLanguages{langs: []string{"pl"}})
	if got, err = svc.Languages(context.Background()); err != nil || !reflect.DeepEqual(got, []string{"pl"}) {
		t.Fatalf("langs = %#v, %v", got, err)
	}
	svc, _ = newLabelService(&stubOptionLanguages{err: errors.New("down")})
	if _, err = svc.Languages(context.Background()); err == nil || !strings.Contains(err.Error(), "down") {
		t.Fatalf("err = %v", err)
	}
}
