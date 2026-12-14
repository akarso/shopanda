package extref_test

import (
	"testing"

	"github.com/akarso/shopanda/pkg/pluginsdk"
	"github.com/akarso/shopanda/pkg/pluginsdk/harness"
	"github.com/akarso/shopanda/plugins/extref"
)

func TestPlugin_AdaptInit(t *testing.T) {
	res, err := harness.AdaptInit(extref.New(), harness.Options{
		Satisfy: []pluginsdk.Capability{pluginsdk.CapCart, pluginsdk.CapPayments},
	})
	if err != nil {
		t.Fatalf("AdaptInit: %v", err)
	}
	if res.Host == nil {
		t.Fatal("expected Host")
	}
}

func TestMethods_QuoteAndInitiate(t *testing.T) {
	q, err := extref.QuotePickupForTest(map[string]any{"amount": int64(700)})
	if err != nil || q.AmountMinor != 700 {
		t.Fatalf("quote = %+v, %v", q, err)
	}
	if _, err := extref.QuotePickupForTest(map[string]any{"amount": "700"}); err == nil {
		t.Fatal("wrong type must fail")
	}
	r, err := extref.InitiateCODForTest("p1")
	if err != nil || !r.Approved || r.Pending {
		t.Fatalf("result = %+v, %v", r, err)
	}
}
