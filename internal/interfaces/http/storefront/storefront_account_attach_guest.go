package storefront

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	orderApp "github.com/akarso/shopanda/internal/application/order"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
)

// GuestOrderAttacher claims guest orders into the signed-in customer's
// account when the contact email equals the verified account email.
type GuestOrderAttacher interface {
	CountGuestOrders(ctx context.Context, customerID string) (int, error)
	AttachGuestOrders(ctx context.Context, customerID string) (int64, error)
}

type storefrontGuestOrderAttacher struct {
	linkService *orderApp.LinkOrderService
}

// NewStorefrontGuestOrderAttacher wraps LinkOrderService as GuestOrderAttacher.
func NewStorefrontGuestOrderAttacher(linkService *orderApp.LinkOrderService) GuestOrderAttacher {
	return &storefrontGuestOrderAttacher{linkService: linkService}
}

func (a *storefrontGuestOrderAttacher) CountGuestOrders(ctx context.Context, customerID string) (int, error) {
	return a.linkService.ClaimableGuestOrderCount(ctx, customerID)
}

func (a *storefrontGuestOrderAttacher) AttachGuestOrders(ctx context.Context, customerID string) (int64, error) {
	return a.linkService.ClaimGuestOrdersForCustomer(ctx, customerID)
}

// WithGuestOrderAttacher enables the "attach guest orders" notice on the
// account orders page.
func (h *StorefrontHandler) WithGuestOrderAttacher(a GuestOrderAttacher) *StorefrontHandler {
	h.guestOrders = a
	return h
}

// applyGuestOrderNotice fills the guest order notice and the outcome of a
// previous attach. A lookup failure only hides the notice.
func (h *StorefrontHandler) applyGuestOrderNotice(r *http.Request, customerID string, page *StorefrontAccountOrdersPageData) {
	if h.guestOrders == nil {
		return
	}
	if raw := r.URL.Query().Get("guest_attached"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			page.SuccessMessage = fmt.Sprintf("%d guest orders were added to your account.", n)
			if n == 1 {
				page.SuccessMessage = "1 guest order was added to your account."
			}
		} else {
			page.SuccessMessage = h.T(r.Context(), "There were no guest orders left to add.")
		}
	}
	if r.URL.Query().Get("guest_attach") == "failed" {
		page.ErrorMessage = h.T(r.Context(), "We could not add your guest orders. Make sure your email address is verified and try again.")
	}
	n, err := h.guestOrders.CountGuestOrders(r.Context(), customerID)
	if err != nil {
		h.log.Error("storefront.account.guest_orders_count_failed", err, map[string]interface{}{
			"customer_id": customerID,
		})
		return
	}
	page.GuestOrderCount = n
	if n > 0 {
		page.CSRFToken = httpshared.CSRFToken(r)
	}
}

// AccountOrdersAttachGuest handles POST /account/orders/attach-guest. It links
// every unclaimed guest order under the customer's verified email. Repeating
// it is harmless: nothing left to link redirects with a zero count.
func (h *StorefrontHandler) AccountOrdersAttachGuest() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.guestOrders == nil {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		customerID, ok := h.requireStorefrontAccount(w, r)
		if !ok {
			return
		}
		linked, err := h.guestOrders.AttachGuestOrders(r.Context(), customerID)
		if err != nil {
			h.log.Error("storefront.account.guest_orders_attach_failed", err, map[string]interface{}{
				"customer_id": customerID,
			})
			http.Redirect(w, r, "/account/orders?guest_attach=failed", http.StatusSeeOther)
			return
		}
		h.log.Info("storefront.account.guest_orders_attached", map[string]interface{}{
			"customer_id": customerID,
			"orders":      linked,
		})
		http.Redirect(w, r, "/account/orders?guest_attached="+strconv.FormatInt(linked, 10), http.StatusSeeOther)
	}
}
