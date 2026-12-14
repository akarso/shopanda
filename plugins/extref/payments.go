package extref

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"os"
	"strconv"

	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

// PaymentMethodInvoice is an async payment: initiate stays pending, a provider
// callback (the route below) settles it later through Host.Payments().
const PaymentMethodInvoice = "example_invoice"

// PaymentTokenEnv holds the shared secret the confirm route checks.
const PaymentTokenEnv = "EXTREF_PAYMENT_TOKEN"

func invoiceSchema() extapi.MethodSchema {
	return extapi.MethodSchema{
		DefaultTitle:     "Invoice (example, async)",
		DefaultSortOrder: 910,
		Fields: []extapi.MethodField{{
			Key: "confirm_token", Label: "Confirmation token", Type: extapi.MethodFieldString,
			Scope: extapi.MethodScopeGlobal, Secret: true, EnvVar: PaymentTokenEnv,
		}},
	}
}

// initiateInvoice stays pending. The Ref is how the later callback names the payment.
func initiateInvoice(_ context.Context, req extapi.PaymentRequest) (extapi.PaymentResult, error) {
	return extapi.PaymentResult{Ref: "inv-" + req.PaymentID, Pending: true}, nil
}

// confirmHandler is the provider callback: POST payment_id, provider_ref and
// status (paid|failed), plus amount_minor and currency for paid, with header X-Extref-Token.
// This is a reference only: a real route needs the provider's signature, replay protection and a rate limit. A real plugin verifies the
// provider's own signature here instead; the port trusts its caller. The port
// is read per request because serve binds it after Init.
func confirmHandler(h pluginsdk.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		want := os.Getenv(PaymentTokenEnv)
		if want == "" {
			http.Error(w, "not configured", http.StatusServiceUnavailable)
			return
		}
		got, wantSum := sha256.Sum256([]byte(r.Header.Get("X-Extref-Token"))), sha256.Sum256([]byte(want))
		if subtle.ConstantTimeCompare(got[:], wantSum[:]) != 1 { // hashed: equal length, no length leak
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		port, ok := h.Payments()
		if !ok {
			http.Error(w, "payments unavailable", http.StatusServiceUnavailable)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		id := r.PostForm.Get("payment_id")
		var err error
		switch r.PostForm.Get("status") {
		case "paid":
			// Pass what the provider says was paid: without it an underpayment completes the order.
			minor, perr := strconv.ParseInt(r.PostForm.Get("amount_minor"), 10, 64)
			if perr != nil {
				http.Error(w, "amount_minor is required", http.StatusBadRequest)
				return
			}
			err = port.MarkPaid(r.Context(), id, r.PostForm.Get("provider_ref"), minor, r.PostForm.Get("currency"))
		case "failed":
			err = port.MarkFailed(r.Context(), id, "extref: provider reported failure")
		default:
			http.Error(w, "status must be paid or failed", http.StatusBadRequest)
			return
		}
		switch {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case pluginsdk.IsNotFound(err):
			http.Error(w, "not found", http.StatusNotFound)
		case pluginsdk.IsValidation(err):
			http.Error(w, "rejected: amount, currency or ref does not match", http.StatusUnprocessableEntity)
		case errors.Is(err, pluginsdk.ErrPaymentNeedsRefund):
			// Alert here in a real plugin: the money is held. 409 tells the provider not to treat it as done.
			http.Error(w, "conflict: manual refund needed", http.StatusConflict)
		case pluginsdk.IsConflict(err):
			http.Error(w, "conflict: payment cannot be settled", http.StatusConflict)
		default:
			http.Error(w, "try again", http.StatusInternalServerError)
		}
	})
}
