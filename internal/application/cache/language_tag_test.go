package cache_test

import (
	"strings"
	"testing"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
)

func TestLanguageTags(t *testing.T) {
	if got := cacheapp.LanguageTag("pl-PL"); got != "lang:pl-pl" {
		t.Errorf("LanguageTag = %q", got)
	}
	if got := strings.Join(cacheapp.LanguageTags("pt-BR"), ","); got != "lang:pt-br,lang:pt" {
		t.Errorf("LanguageTags = %q", got)
	}
	if got := cacheapp.LanguageTags(""); len(got) != 0 {
		t.Errorf("empty language: %v", got)
	}
	if !cacheapp.IsFPCTag(cacheapp.LanguageTag("pl")) {
		t.Error("language tags are FPC tags")
	}
}
