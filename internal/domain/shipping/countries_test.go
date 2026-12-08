package shipping

import "testing"

func TestActiveCountryCodes_DedupesAndSkipsInactive(t *testing.T) {
	active, err := NewZone("z-1", "Europe", []string{"pl", "DE", "UK"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	again, err := NewZone("z-2", "Again", []string{"de"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	inactive, err := NewZone("z-3", "Paused", []string{"FR"}, 9)
	if err != nil {
		t.Fatal(err)
	}
	inactive.Active = false

	got := ActiveCountryCodes([]Zone{inactive, again, active})
	want := []string{"DE", "GB", "PL"}
	if len(got) != len(want) {
		t.Fatalf("codes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("codes = %v, want %v", got, want)
		}
	}
	if !SellsTo([]Zone{active}, "uk") {
		t.Fatal("UK should match the GB code on the zone")
	}
	if SellsTo([]Zone{inactive}, "FR") {
		t.Fatal("inactive zone should not sell to FR")
	}
	if SellsTo([]Zone{active}, "FR") {
		t.Fatal("FR is not on an active zone")
	}
}
