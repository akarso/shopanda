package stripepay_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/akarso/shopanda/internal/infrastructure/stripepay"
)

// PR-1922 (F10): the refund idempotency key names the refund, not the amount.

func newKeyRecordingProvider(t *testing.T) (*stripepay.Provider, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"id": "re_1", "status": "succeeded"})
	}))
	t.Cleanup(srv.Close)
	p, err := stripepay.NewProvider("sk_test_123", stripepay.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	return p, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), keys...)
	}
}

func TestProvider_Refund_SameAmountDifferentRefundsUseDifferentKeys(t *testing.T) {
	p, keys := newKeyRecordingProvider(t)
	ctx := context.Background()
	for _, ref := range []string{"ret-a", "ret-b"} {
		if _, err := p.Refund(ctx, "pi_1", 500, "eur", ref); err != nil {
			t.Fatalf("Refund %s: %v", ref, err)
		}
	}
	got := keys()
	want := []string{"refund:pi_1:ret-a", "refund:pi_1:ret-b"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("keys = %v, want %v", got, want)
	}
}

func TestProvider_Refund_RetryKeepsKey(t *testing.T) {
	p, keys := newKeyRecordingProvider(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := p.Refund(ctx, "pi_1", 500, "eur", "ret-a"); err != nil {
			t.Fatalf("Refund: %v", err)
		}
	}
	got := keys()
	if len(got) != 2 || got[0] != got[1] || got[0] != "refund:pi_1:ret-a" {
		t.Fatalf("keys = %v, want the same key refund:pi_1:ret-a twice", got)
	}
}

func TestProvider_Refund_EmptyReference(t *testing.T) {
	p, keys := newKeyRecordingProvider(t)
	if _, err := p.Refund(context.Background(), "pi_1", 500, "eur", ""); err == nil {
		t.Fatal("expected error for empty refund reference")
	}
	if n := len(keys()); n != 0 {
		t.Fatalf("requests = %d, want 0", n)
	}
}
