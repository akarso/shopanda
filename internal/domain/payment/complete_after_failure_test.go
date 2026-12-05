package payment

import "testing"

// PR-1920: only a failed payment completes late; Refund works after it.
func TestPayment_CompleteAfterFailure(t *testing.T) {
	p, _ := NewPayment("pay-1", "ord-1", MethodStripe, validAmount())
	p.ProviderRef = "pi_1"
	if err := p.Fail(); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	if err := p.CompleteAfterFailure(""); err != nil {
		t.Fatalf("CompleteAfterFailure: %v", err)
	}
	if p.Status() != StatusCompleted {
		t.Fatalf("Status = %q, want completed", p.Status())
	}
	if p.ProviderRef != "pi_1" {
		t.Fatalf("ProviderRef = %q, want pi_1 kept", p.ProviderRef)
	}
	if err := p.Refund(); err != nil {
		t.Fatalf("Refund after late completion: %v", err)
	}
}

func TestPayment_CompleteAfterFailure_SetsProviderRef(t *testing.T) {
	p, _ := NewPayment("pay-1", "ord-1", MethodStripe, validAmount())
	_ = p.Fail()
	if err := p.CompleteAfterFailure("pi_2"); err != nil {
		t.Fatalf("CompleteAfterFailure: %v", err)
	}
	if p.ProviderRef != "pi_2" {
		t.Fatalf("ProviderRef = %q, want pi_2", p.ProviderRef)
	}
}

func TestPayment_CompleteAfterFailure_OnlyFromFailed(t *testing.T) {
	pending, _ := NewPayment("pay-1", "ord-1", MethodStripe, validAmount())
	if err := pending.CompleteAfterFailure("pi"); err == nil {
		t.Fatal("pending: want error")
	}
	completed, _ := NewPayment("pay-2", "ord-1", MethodStripe, validAmount())
	_ = completed.Complete("pi")
	if err := completed.CompleteAfterFailure("pi"); err == nil {
		t.Fatal("completed: want error")
	}
	refunded, _ := NewPayment("pay-3", "ord-1", MethodStripe, validAmount())
	_ = refunded.Complete("pi")
	_ = refunded.Refund()
	if err := refunded.CompleteAfterFailure("pi"); err == nil {
		t.Fatal("refunded: want error")
	}
	if refunded.Status() != StatusRefunded {
		t.Fatalf("Status = %q, want refunded unchanged", refunded.Status())
	}
}
