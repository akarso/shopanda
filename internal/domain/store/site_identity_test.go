package store

import "testing"

func TestNewSiteIdentity_OK(t *testing.T) {
	id, err := NewSiteIdentity("store-1", "Acme", "Tools", "asset-1", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if id.StoreID != "store-1" || id.Title != "Acme" || id.LogoMediaID != "asset-1" || id.LogoCleared {
		t.Fatalf("unexpected %+v", id)
	}
}

func TestNewSiteIdentity_MediaIDClearsClearedFlag(t *testing.T) {
	id, err := NewSiteIdentity("store-1", "", "", "asset-1", "", true, true)
	if err != nil {
		t.Fatal(err)
	}
	if id.LogoCleared {
		t.Fatalf("logo media id must clear logo_cleared: %+v", id)
	}
	if !id.FaviconCleared {
		t.Fatalf("favicon stays cleared when favicon media id empty: %+v", id)
	}
}

func TestNewSiteIdentity_RejectsBadMediaID(t *testing.T) {
	if _, err := NewSiteIdentity("store-1", "", "", "../x", "", false, false); err == nil {
		t.Fatal("expected error")
	}
}

func TestNewSiteIdentity_RequiresStoreID(t *testing.T) {
	if _, err := NewSiteIdentity("", "t", "", "", "", false, false); err == nil {
		t.Fatal("expected error")
	}
}
