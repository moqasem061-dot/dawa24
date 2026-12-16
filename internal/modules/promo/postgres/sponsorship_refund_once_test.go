package postgres

import (
	"os"
	"strings"
	"testing"
)

// Audit H1/M2: the SQL that withdraws a sponsorship request must match only a
// request that is still withdrawable, and must refund in the same transaction.
// The service tests use a mock for the repository; this gate reads the SQL.
func TestSponsorshipWithdrawalSQLIsGuarded(t *testing.T) {
	src, err := os.ReadFile("sponsorship.go")
	if err != nil {
		t.Fatalf("read sponsorship.go: %v", err)
	}
	tests := []struct {
		fn   string
		must []string
	}{
		{"func (r *Repository) CancelSponsorshipRequest(", []string{
			"admin_status = 'cancelled'",
			"AND status = 'pending' AND admin_status = 'pending'",
			"promo.WithdrawalRefund(",
			"consumeCreditsTx(txCtx, tx,",
		}},
		{"func (r *Repository) UpdateSponsorshipRequestAdminStatus(", []string{
			"admin_status IN ('pending','approved') AND status IN ('pending','active')",
			"WHERE id = $4 AND `+guard+`",
			"promo.WithdrawalRefund(",
			"consumeCreditsTx(txCtx, tx,",
		}},
		{"func (r *Repository) ActivateSponsorshipRequest(", []string{
			"WHERE id = $1 AND admin_status = 'pending' AND status = 'pending'",
		}},
	}
	for _, tt := range tests {
		body, ok := functionBody(string(src), tt.fn)
		if !ok {
			t.Fatalf("%s not found; this gate is checking nothing", tt.fn)
		}
		for _, m := range tt.must {
			if !strings.Contains(body, m) {
				t.Errorf("%s: missing %q", tt.fn, m)
			}
		}
		if strings.Contains(body, "ConsumeSponsorshipCredits(") {
			t.Errorf("%s refunds in a separate transaction", tt.fn)
		}
	}
}

func TestMigration276BuildsTheRefundOnceIndex(t *testing.T) {
	src, err := os.ReadFile("../../../../db/migrations/276_sponsorship_refund_once.up.sql")
	if err != nil {
		t.Fatalf("read migration 276: %v", err)
	}
	s := string(src)
	for _, m := range []string{
		"CREATE UNIQUE INDEX IF NOT EXISTS sponsorship_credit_entries_refund_once",
		"(entity_type, entity_id, reason)",
		"WHERE reason = 'sponsorship_rejected' AND entity_id IS NOT NULL",
		"'cancelled'",
	} {
		if !strings.Contains(s, m) {
			t.Errorf("migration 276 is missing %q", m)
		}
	}
}
