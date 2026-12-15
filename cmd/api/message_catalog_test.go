package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMessageCatalog(t *testing.T) {
	dir := t.TempDir()
	pack := "language: pl\nmessages:\n  \"Add to cart\": \"Dodaj do koszyka\"\n"
	if err := os.WriteFile(filepath.Join(dir, "pl.yaml"), []byte(pack), 0o644); err != nil {
		t.Fatal(err)
	}
	cat, err := loadMessageCatalog(dir, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got := cat.Lookup("pl-PL", "Add to cart"); got != "Dodaj do koszyka" {
		t.Fatalf("installed pack: got %q", got)
	}
	if got := cat.Lookup("de", "Add to cart"); got != "Add to cart" {
		t.Fatalf("msgid fallback: got %q", got)
	}

	core, err := loadMessageCatalog("", nil)
	if err != nil || core == nil {
		t.Fatalf("core only: %v", err)
	}
}

func TestLoadMessageCatalog_Errors(t *testing.T) {
	if _, err := loadMessageCatalog(filepath.Join(t.TempDir(), "missing"), nil); err == nil || !strings.Contains(err.Error(), "i18n packs_dir") {
		t.Fatalf("missing dir: got %v", err)
	}
	dir := t.TempDir()
	bad := "language: pl\nmessages:\n  \"Items\":\n    one: \"przedmiot\"\n"
	if err := os.WriteFile(filepath.Join(dir, "pl.yaml"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := loadMessageCatalog(dir, nil)
	if err == nil || !strings.Contains(err.Error(), "pl.yaml") || !strings.Contains(err.Error(), "Items") {
		t.Fatalf("invalid pack: got %v", err)
	}
}
