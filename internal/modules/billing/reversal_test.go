package billing

import (
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

func m(minor int64) money.Amount { return money.FromMinor(minor) }

// Audit M1: an admin reversal has the opposite sign of the original row.
func TestPlanReversal(t *testing.T) {
	tests := []struct {
		name         string
		original     money.Amount
		balance      money.Amount
		pending      money.Amount
		wantDelta    int64
		wantNext     int64
		wantConflict bool
		wantInvalid  bool
	}{
		{"a deposit credit is debited back", m(100000), m(250000), m(0), -100000, 150000, false, false},
		{"an order debit is credited back", m(-45050), m(1000), m(0), 45050, 46050, false, false},
		{"reversing a credit to exactly zero", m(100000), m(100000), m(0), -100000, 0, false, false},
		{"a credit the wallet no longer holds is refused", m(100000), m(99999), m(0), 0, 0, true, false},
		{"money held by a pending withdrawal is not available", m(100000), m(150000), m(60000), 0, 0, true, false},
		{"pending withdrawal leaves enough", m(100000), m(250000), m(150000), -100000, 150000, false, false},
		{"order debit credit ignores pending withdrawals", m(-500), m(0), m(0), 500, 500, false, false},
		{"zero amount", m(0), m(100), m(0), 0, 0, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := PlanReversal(tt.original, tt.balance, tt.pending)
			switch {
			case tt.wantConflict:
				if apperr.KindOf(err) != apperr.KindConflict {
					t.Fatalf("want conflict, got %v", err)
				}
				return
			case tt.wantInvalid:
				if apperr.KindOf(err) != apperr.KindValidation {
					t.Fatalf("want validation, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Delta.Minor() != tt.wantDelta || got.NextBalance.Minor() != tt.wantNext {
				t.Fatalf("delta/next = %d/%d, want %d/%d", got.Delta.Minor(), got.NextBalance.Minor(), tt.wantDelta, tt.wantNext)
			}
		})
	}
}

// Audit H2: the review pin.
func TestDepositReviewPin(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC)
	pin := DepositReviewPin{Amount: m(100000), UpdatedAt: at}

	if err := pin.Check(m(100000), at); err != nil {
		t.Fatalf("unchanged deposit refused: %v", err)
	}
	if err := pin.Check(m(100000), at.Add(500*time.Nanosecond)); err != nil {
		t.Fatalf("sub-microsecond difference must not matter: %v", err)
	}
	for name, c := range map[string]struct {
		amt money.Amount
		at  time.Time
	}{
		"amount raised":         {m(10000000), at},
		"amount lowered":        {m(99999), at},
		"edited, same amount":   {m(100000), at.Add(time.Second)},
		"edited, amount raised": {m(200000), at.Add(time.Second)},
	} {
		if err := pin.Check(c.amt, c.at); apperr.KindOf(err) != apperr.KindConflict {
			t.Errorf("%s: want conflict, got %v", name, err)
		}
	}
}

func TestParseDepositReviewPin(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC)
	good, err := ParseDepositReviewPin("1000.00", FormatDepositReviewTime(at))
	if err != nil || good.Amount.Minor() != 100000 || !good.UpdatedAt.Equal(at) {
		t.Fatalf("round trip failed: %+v %v", good, err)
	}
	for _, c := range [][2]string{{"", ""}, {"1000.00", ""}, {"", "2026-12-01T10:00:00Z"}, {"abc", "2026-12-01T10:00:00Z"}, {"1000.00", "yesterday"}} {
		if _, err := ParseDepositReviewPin(c[0], c[1]); apperr.KindOf(err) != apperr.KindValidation {
			t.Errorf("ParseDepositReviewPin(%q,%q): want validation, got %v", c[0], c[1], err)
		}
	}
}

// Audit L9.
func TestMaskDestination(t *testing.T) {
	tests := map[string]string{
		"":                           "****",
		"1234":                       "****",
		"01012345678":                "****5678",
		"EG12 0003 0000 0000 123456": "****3456",
		"٠١٠١٢٣٤٥٦٧٨":                "****٥٦٧٨",
	}
	for in, want := range tests {
		if got := MaskDestination(in); got != want {
			t.Errorf("MaskDestination(%q) = %q, want %q", in, got, want)
		}
	}
}
