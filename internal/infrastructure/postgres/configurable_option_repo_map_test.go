package postgres

import (
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestMapConfigurableOptionError(t *testing.T) {
	productFK := mapConfigurableOptionError(&pgconn.PgError{Code: "23503"}, false)
	if !apperror.Is(productFK, apperror.CodeNotFound) || !strings.Contains(productFK.Error(), "product not found") {
		t.Fatalf("product fk = %v", productFK)
	}
	valueFK := mapConfigurableOptionError(&pgconn.PgError{Code: "23503"}, true)
	if !apperror.Is(valueFK, apperror.CodeValidation) || strings.Contains(valueFK.Error(), "product not found") {
		t.Fatalf("value fk = %v", valueFK)
	}
	if err := mapConfigurableOptionError(&pgconn.PgError{Code: "22P02"}, false); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("product 22P02 = %v", err)
	}
	if err := mapConfigurableOptionError(&pgconn.PgError{Code: "23505"}, false); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("unique = %v", err)
	}
}
