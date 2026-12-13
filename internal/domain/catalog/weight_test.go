package catalog

import "testing"

func grams(n int64) *int64 { return &n }

func TestParseWeightKg(t *testing.T) {
	cases := []struct {
		in    string
		want  *int64
		error bool
	}{
		{in: "", want: nil},
		{in: "  ", want: nil},
		{in: "1,25", want: grams(1250)},
		{in: "1.25", want: grams(1250)},
		{in: " 0,5 ", want: grams(500)},
		{in: "2", want: grams(2000)},
		{in: "0", want: grams(0)},
		{in: "0.001", want: grams(1)},
		{in: ",5", want: grams(500)},
		{in: "12.", want: grams(12000)},
		{in: "0.0005", error: true}, // below one gram
		{in: "-1", error: true},
		{in: "1,2,3", error: true},
		{in: "1.2.3", error: true},
		{in: "abc", error: true},
		{in: "1e3", error: true},
		{in: "3000000", error: true}, // over MaxWeightGrams
	}
	for _, c := range cases {
		got, err := ParseWeightKg(c.in)
		if c.error {
			if err == nil {
				t.Errorf("ParseWeightKg(%q) = %v, want error", c.in, deref(got))
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseWeightKg(%q) error: %v", c.in, err)
			continue
		}
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("ParseWeightKg(%q) = %v, want %v", c.in, deref(got), deref(c.want))
		}
	}
}

func deref(p *int64) interface{} {
	if p == nil {
		return nil
	}
	return *p
}

func TestFormatWeightKg(t *testing.T) {
	for in, want := range map[int64]string{0: "0", 1: "0.001", 500: "0.5", 1250: "1.25", 2000: "2", 1234567: "1234.567"} {
		if got := FormatWeightKg(in); got != want {
			t.Errorf("FormatWeightKg(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultHasWeight(t *testing.T) {
	for _, typ := range AllTypes() {
		want := typ != TypeVirtual && typ != TypeDownloadable
		if got := DefaultHasWeight(typ); got != want {
			t.Errorf("DefaultHasWeight(%s) = %v, want %v", typ, got, want)
		}
	}
	p, err := NewProduct("p1", "P", "p")
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasWeight || p.WeightGrams != nil {
		t.Fatalf("new product: HasWeight=%v WeightGrams=%v, want true/nil", p.HasWeight, p.WeightGrams)
	}
}

func TestProductShipsByWeight(t *testing.T) {
	if !(Product{Type: TypeSimple, HasWeight: true}).ShipsByWeight() {
		t.Error("physical product with has_weight must ship by weight")
	}
	if (Product{Type: TypeSimple, HasWeight: false}).ShipsByWeight() {
		t.Error("has_weight=false never ships by weight")
	}
	// A virtual product never ships by weight, whatever the stored flag says.
	if (Product{Type: TypeVirtual, HasWeight: true}).ShipsByWeight() {
		t.Error("virtual product must not ship by weight")
	}
}

func TestProductValidateWeight(t *testing.T) {
	p, _ := NewProduct("p1", "P", "p")
	p.WeightGrams = grams(-1)
	if err := p.Validate(); err == nil {
		t.Error("negative weight must fail")
	}
	p.WeightGrams = grams(MaxWeightGrams + 1)
	if err := p.Validate(); err == nil {
		t.Error("weight over the maximum must fail")
	}
	p.WeightGrams = grams(MaxWeightGrams)
	if err := p.Validate(); err != nil {
		t.Errorf("max weight: %v", err)
	}
}

func TestCartWeight(t *testing.T) {
	physical := &Product{ID: "p1", Type: TypeSimple, HasWeight: true, WeightGrams: grams(1000)}
	noWeight := &Product{ID: "p2", Type: TypeSimple, HasWeight: true}
	weightless := &Product{ID: "p3", Type: TypeSimple, HasWeight: false}
	virtual := &Product{ID: "p4", Type: TypeVirtual, HasWeight: true}

	var w CartWeight
	w.Add(physical, &Variant{ID: "v1"}, 2)                            // 2 x product 1000 g
	w.Add(physical, &Variant{ID: "v2", WeightGrams: grams(250)}, 3)   // 3 x variant override 250 g
	w.Add(weightless, &Variant{ID: "v3", WeightGrams: grams(900)}, 1) // skipped
	w.Add(virtual, &Variant{ID: "v4"}, 5)                             // skipped
	if w.Grams != 2750 || w.Unknown {
		t.Fatalf("weight = %+v, want 2750 g known", w)
	}
	w.Add(noWeight, &Variant{ID: "v5"}, 1)
	if !w.Unknown || w.Grams != 2750 {
		t.Fatalf("weight = %+v, want unknown with 2750 g counted", w)
	}
	var missing CartWeight
	missing.Add(nil, &Variant{ID: "v6"}, 1)
	if !missing.Unknown {
		t.Fatal("a line without its product must make the weight unknown")
	}
	var variantOnly CartWeight
	variantOnly.Add(noWeight, &Variant{ID: "v7", WeightGrams: grams(40)}, 2)
	if variantOnly.Unknown || variantOnly.Grams != 80 {
		t.Fatalf("variant weight must fill a missing product weight: %+v", variantOnly)
	}
}
