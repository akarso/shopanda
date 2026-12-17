package admin_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/requestctx"
)

// PR-1918i2: the request id goes into the entry's details and its log
// line; a request id given in the details is kept; without one, none.
func TestAuditor_LogAction_RequestID(t *testing.T) {
	repo := &mockAuditLogRepo{}
	var out bytes.Buffer
	auditor := admin.NewAuditor(logger.NewWithWriter(&out, "info"))
	auditor.SetAuditLogRepository(repo)
	ctx := requestctx.WithRequestID(context.Background(), "req-123")

	auditor.LogAction(ctx, admin.AuditEntry{AdminID: "a", Action: admin.AuditPriceUpdate, Result: "success"})
	auditor.LogAction(ctx, admin.AuditEntry{AdminID: "a", Action: admin.AuditPriceUpdate, Result: "error", Error: "boom",
		Details: map[string]interface{}{"request_id": "given"}})
	auditor.LogAction(context.Background(), admin.AuditEntry{AdminID: "a", Action: admin.AuditPriceUpdate, Result: "success"})

	if got := repo.inserted[0].Metadata["request_id"]; got != "req-123" {
		t.Fatalf("entry request_id = %v", got)
	}
	if got := repo.inserted[1].Metadata["request_id"]; got != "given" {
		t.Fatalf("a request_id in the details is kept: %v", got)
	}
	if _, ok := repo.inserted[2].Metadata["request_id"]; ok {
		t.Fatalf("no request id, none stored: %+v", repo.inserted[2].Metadata)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], `"request_id":"req-123"`) || !strings.Contains(lines[1], `"request_id":"req-123"`) || strings.Contains(lines[2], "request_id") {
		t.Fatalf("log lines = %s", out.String())
	}
}
