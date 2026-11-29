package supplierpay

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestInvoiceTransitions(t *testing.T) {
	all := []InvoiceStatus{
		StatusNeedsConnection, StatusPreparing, StatusAwaitingPayment, StatusPaid,
		StatusCancelled, StatusRefundDue, StatusRefunded,
	}
	allowed := map[[2]InvoiceStatus]bool{
		{StatusNeedsConnection, StatusPreparing}: true,
		{StatusNeedsConnection, StatusCancelled}: true,
		{StatusPreparing, StatusAwaitingPayment}: true,
		{StatusPreparing, StatusCancelled}:       true,
		{StatusAwaitingPayment, StatusPaid}:      true,
		{StatusAwaitingPayment, StatusCancelled}: true,
		{StatusPaid, StatusRefundDue}:            true,
		{StatusRefundDue, StatusRefunded}:        true,
	}
	for _, from := range all {
		for _, to := range all {
			want := allowed[[2]InvoiceStatus{from, to}]
			if got := CanTransition(from, to); got != want {
				t.Errorf("CanTransition(%s -> %s) = %v, want %v", from, to, got, want)
			}
		}
	}
	for _, s := range []InvoiceStatus{StatusCancelled, StatusRefunded} {
		if !s.IsFinal() {
			t.Errorf("%s must be final", s)
		}
	}
	for _, s := range []InvoiceStatus{StatusNeedsConnection, StatusPreparing, StatusAwaitingPayment, StatusPaid, StatusRefundDue} {
		if s.IsFinal() {
			t.Errorf("%s must not be final", s)
		}
	}
	if CanTransition("bogus", StatusPaid) || CanTransition(StatusPaid, "bogus") {
		t.Error("unknown statuses must never transition")
	}
}

func TestNextCheckSchedule(t *testing.T) {
	since := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		age      time.Duration
		want     time.Duration // delay from now; ignored when stop
		wantStop bool
	}{
		{"just created", 0, 5 * time.Minute, false},
		{"30 minutes", 30 * time.Minute, 5 * time.Minute, false},
		{"59 minutes", 59 * time.Minute, 5 * time.Minute, false},
		{"exactly one hour", time.Hour, time.Hour, false},
		{"one day", 24 * time.Hour, time.Hour, false},
		{"47 hours", 47 * time.Hour, time.Hour, false},
		{"exactly 48 hours", 48 * time.Hour, 24 * time.Hour, false},
		{"ten days", 10 * 24 * time.Hour, 24 * time.Hour, false},
		{"89 days", 89 * 24 * time.Hour, 24 * time.Hour, false},
		{"exactly 90 days", 90 * 24 * time.Hour, 0, true},
		{"a year", 365 * 24 * time.Hour, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := since.Add(tc.age)
			got, ok := NextCheckAt(since, now)
			if tc.wantStop {
				if ok {
					t.Fatalf("expected no further checks, got %v", got)
				}
				return
			}
			if !ok || got.Sub(now) != tc.want {
				t.Fatalf("NextCheckAt = %v (ok=%v), want now+%v", got, ok, tc.want)
			}
		})
	}
}

func TestCreateBackoff(t *testing.T) {
	for attempt, want := range map[int]time.Duration{
		1: time.Minute, 2: 5 * time.Minute, 3: 15 * time.Minute, 4: time.Hour, 5: time.Hour, 20: time.Hour,
	} {
		if got := CreateBackoff(attempt); got != want {
			t.Errorf("CreateBackoff(%d) = %v, want %v", attempt, got, want)
		}
	}
	if CreateBackoff(0) != time.Minute {
		t.Error("attempt 0 must behave like the first retry")
	}
}

var referencePattern = regexp.MustCompile(`^D24-[A-Za-z0-9._-]+-[A-Z2-7]{8}$`)

func TestNewSupplierReference(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 2000; i++ {
		ref, err := NewSupplierReference("2608270001-1")
		if err != nil {
			t.Fatal(err)
		}
		if !referencePattern.MatchString(ref) || !strings.HasPrefix(ref, "D24-2608270001-1-") {
			t.Fatalf("bad reference %q", ref)
		}
		if seen[ref] {
			t.Fatalf("reference %q repeated: the suffix is not random", ref)
		}
		seen[ref] = true
	}
	// Characters that are not safe in a reference are replaced, never dropped
	// silently into something that could collide.
	ref, err := NewSupplierReference("A/B #7")
	if err != nil || !referencePattern.MatchString(ref) || strings.ContainsAny(ref, "/# ") {
		t.Fatalf("unsafe shipment number produced %q, %v", ref, err)
	}
	if _, err := NewSupplierReference(""); err == nil {
		t.Error("an empty shipment number must be refused")
	}
}

func TestNormalizeMobile(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"01012345678", "01012345678", true},
		{"010 1234 5678", "01012345678", true},
		{"010-1234-5678", "01012345678", true},
		{"+201012345678", "01012345678", true},
		{"00201012345678", "01012345678", true},
		{"201012345678", "01012345678", true},
		{"01112345678", "01112345678", true},
		{"01212345678", "01212345678", true},
		{"01512345678", "01512345678", true},
		{"٠١٠١٢٣٤٥٦٧٨", "01012345678", true}, // Arabic-Indic digits
		{"01312345678", "", false},           // 013 is not a mobile prefix
		{"0101234567", "", false},            // too short
		{"010123456789", "", false},          // too long
		{"0221234567", "", false},            // landline
		{"abc", "", false},
		{"", "", false},
		{"01012345678; DROP", "", false},
	} {
		got, ok := NormalizeMobile(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeMobile(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestMobileSuffix(t *testing.T) {
	if got := MobileSuffix("01012345678"); got != "678" {
		t.Errorf("MobileSuffix = %q", got)
	}
	if got := MobileSuffix("12"); got != "" {
		t.Errorf("a too-short value must not be echoed, got %q", got)
	}
}

func TestDerivePaymentStatus(t *testing.T) {
	S := func(s ...InvoiceStatus) []InvoiceStatus { return s }
	for _, tc := range []struct {
		name string
		in   []InvoiceStatus
		want OrderPaymentStatus
	}{
		{"no invoices", nil, PaymentUnpaid},
		{"all cancelled", S(StatusCancelled, StatusCancelled), PaymentUnpaid},
		{"awaiting", S(StatusAwaitingPayment), PaymentUnpaid},
		{"preparing and needs connection", S(StatusPreparing, StatusNeedsConnection), PaymentUnpaid},
		{"one paid of one", S(StatusPaid), PaymentPaid},
		{"all paid", S(StatusPaid, StatusPaid), PaymentPaid},
		{"paid ignoring a cancelled shipment", S(StatusPaid, StatusCancelled), PaymentPaid},
		{"some paid", S(StatusPaid, StatusAwaitingPayment), PaymentPartiallyPaid},
		{"some paid, one preparing", S(StatusPaid, StatusPreparing, StatusCancelled), PaymentPartiallyPaid},
		{"refund due on the only invoice", S(StatusRefundDue), PaymentPartiallyRefunded},
		{"refund due on one of two", S(StatusRefundDue, StatusPaid), PaymentPartiallyRefunded},
		{"refunded one of two", S(StatusRefunded, StatusPaid), PaymentPartiallyRefunded},
		{"all refunded", S(StatusRefunded, StatusRefunded), PaymentRefunded},
		{"refunded plus cancelled", S(StatusRefunded, StatusCancelled), PaymentRefunded},
		{"refunded and refund due", S(StatusRefunded, StatusRefundDue), PaymentPartiallyRefunded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DerivePaymentStatus(tc.in); got != tc.want {
				t.Fatalf("DerivePaymentStatus(%v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestReturnTokenIsOpaqueAndHashed(t *testing.T) {
	tok1, h1, err := NewReturnToken()
	if err != nil {
		t.Fatal(err)
	}
	tok2, h2, _ := NewReturnToken()
	if tok1 == tok2 || string(h1) == string(h2) {
		t.Fatal("tokens must be random")
	}
	if len(tok1) < 22 || strings.ContainsAny(tok1, "+/= ") {
		t.Fatalf("token %q is too short or not URL safe", tok1)
	}
	if len(h1) != 32 {
		t.Fatalf("hash length = %d, want 32 (SHA-256)", len(h1))
	}
	if string(HashReturnToken(tok1)) != string(h1) {
		t.Fatal("HashReturnToken must reproduce the stored hash")
	}
	if strings.Contains(string(h1), tok1) {
		t.Fatal("the hash contains the token")
	}
}

func TestConnectionUsableForNewInvoices(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name string
		c    Connection
		want bool
	}{
		{"active", Connection{Status: ConnActive}, true},
		{"off", Connection{Status: ConnOff}, false},
		{"disconnected", Connection{Status: ConnDisconnected}, false},
		{"suspended", Connection{Status: ConnActive, AdminSuspendedAt: &now}, false},
	} {
		if got := tc.c.UsableForNewInvoices(); got != tc.want {
			t.Errorf("%s: UsableForNewInvoices = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCredentialAAD(t *testing.T) {
	got := string(CredentialAAD(42, "client_secret", 3))
	if got != "supplierpay.connection:42:client_secret:3" {
		t.Fatalf("AAD = %q", got)
	}
	// The three fields and two versions never share an AAD.
	seen := map[string]bool{}
	for _, f := range []string{ColClientID, ColClientSecret, ColSigningKey, ColToken} {
		for _, v := range []int{1, 2} {
			k := string(CredentialAAD(7, f, v))
			if seen[k] {
				t.Fatalf("AAD %q repeated", k)
			}
			seen[k] = true
		}
	}
}

func TestClientIDHint(t *testing.T) {
	// A short ID would be shown whole, so IDs under 8 characters show no hint.
	for in, want := range map[string]string{"abcdef1234": "1234", "12345678": "5678", "abc": "", "": "", "  xy9z  ": ""} {
		if got := ClientIDHint(in); got != want {
			t.Errorf("ClientIDHint(%q) = %q, want %q", in, got, want)
		}
	}
}
