package cart_test

import (
	"context"
	"testing"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
)

const claimDesignField = "acme.design_id"

// setupClaimExclusive builds a cart service with one ExclusiveString
// cart-item field. private makes it VisibilityPrivate + PluginOnlyWrite.
func setupClaimExclusive(t *testing.T, private bool) (*cartApp.Service, *extensionapp.ValueService, context.Context) {
	t.Helper()
	reg := extensionapp.NewRegistry()
	def := domainext.FieldDef{
		Code: claimDesignField, Label: "Design", Type: domainext.FieldTypeString,
		Scope: domainext.TargetCartItem, StorageMode: domainext.StorageStored,
		Access: domainext.Access{ExclusiveString: true},
	}
	if private {
		def.Visibility = domainext.VisibilityPrivate
		def.Access.PluginOnlyWrite = true
	}
	if err := reg.RegisterOwned(def, "acme"); err != nil {
		t.Fatal(err)
	}
	values := extensionapp.NewValueService(reg, newMemCartExtensionValueRepo())
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	vr, pr := cartApp.PermissiveCatalogRepos()
	svc := cartApp.NewService(newStubCartRepo(), prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), values, nil)
	ctx := context.Background()
	if private {
		ctx = extensionapp.WithPluginWrite(ctx, "acme", claimDesignField)
	}
	return svc, values, ctx
}

// addDesignLine adds var-1 with qty and an optional design value.
func addDesignLine(t *testing.T, svc *cartApp.Service, ctx context.Context, cartID, customerID string, qty int, design string) {
	t.Helper()
	opts := cartApp.AddItemOptions{}
	if design != "" {
		opts.Extensions = []domainext.ValueInput{{FieldCode: claimDesignField, Value: design}}
	}
	if _, err := svc.AddItem(ctx, cartID, customerID, "var-1", qty, opts); err != nil {
		t.Fatalf("AddItem %s: %v", cartID, err)
	}
}

func storedDesign(t *testing.T, values *extensionapp.ValueService, cartID string) string {
	t.Helper()
	listed, err := values.ListByCartItems(context.Background(), cartID, []string{"var-1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range listed["var-1"] {
		if v.FieldCode == claimDesignField && v.Payload.StringValue != nil {
			return *v.Payload.StringValue
		}
	}
	return ""
}

type claimExclusiveCase struct {
	name        string
	private     bool
	customerDes string
	guestDes    string
	wantQty     int
	wantDesign  string
	wantDropped bool
	customerQty int
	guestQty    int
}

func TestService_ClaimGuestCart_ExclusiveString(t *testing.T) {
	cases := []claimExclusiveCase{
		{name: "different value drops guest line", customerDes: "design-a", guestDes: "design-b", customerQty: 1, guestQty: 2, wantQty: 1, wantDesign: "design-a", wantDropped: true},
		{name: "private different value drops guest line", private: true, customerDes: "design-a", guestDes: "design-b", customerQty: 1, guestQty: 2, wantQty: 1, wantDesign: "design-a", wantDropped: true},
		{name: "same value merges", customerDes: "design-a", guestDes: "design-a", customerQty: 1, guestQty: 2, wantQty: 3, wantDesign: "design-a"},
		{name: "value only on guest merges and copies", customerDes: "", guestDes: "design-b", customerQty: 1, guestQty: 2, wantQty: 3, wantDesign: "design-b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, values, ctx := setupClaimExclusive(t, tc.private)
			customerCart, err := svc.CreateCart(ctx, "cust-1", "EUR")
			if err != nil {
				t.Fatal(err)
			}
			addDesignLine(t, svc, ctx, customerCart.ID, "cust-1", tc.customerQty, tc.customerDes)
			guestCart, err := svc.CreateCart(ctx, "", "EUR")
			if err != nil {
				t.Fatal(err)
			}
			addDesignLine(t, svc, ctx, guestCart.ID, "", tc.guestQty, tc.guestDes)

			out, err := svc.ClaimGuestCartResult(ctx, guestCart.ID, "cust-1")
			if err != nil {
				t.Fatalf("ClaimGuestCartResult: %v", err)
			}
			if out.Cart.ID != customerCart.ID {
				t.Fatalf("cart id = %q, want customer cart %q", out.Cart.ID, customerCart.ID)
			}
			if len(out.Cart.Items) != 1 || out.Cart.Items[0].Quantity != tc.wantQty {
				t.Fatalf("items = %+v, want one line qty %d", out.Cart.Items, tc.wantQty)
			}
			if got := storedDesign(t, values, customerCart.ID); got != tc.wantDesign {
				t.Fatalf("design = %q, want %q", got, tc.wantDesign)
			}
			dropped := len(out.DroppedVariantIDs) == 1 && out.DroppedVariantIDs[0] == "var-1"
			if dropped != tc.wantDropped || (!tc.wantDropped && len(out.DroppedVariantIDs) != 0) {
				t.Fatalf("DroppedVariantIDs = %v, want dropped=%v", out.DroppedVariantIDs, tc.wantDropped)
			}
		})
	}
}
