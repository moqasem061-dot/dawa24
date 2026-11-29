package supplierpay

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// ProviderStryve is the only payment provider today.
const ProviderStryve = "stryve"

// PendingHold is how long a replaced set of credentials waits before it takes
// effect. A stolen session cannot redirect payments faster than the real owner
// can notice the alert (research R16).
const PendingHold = 24 * time.Hour

// ---------------------------------------------------------------------------
// Invoices
// ---------------------------------------------------------------------------

// InvoiceStatus is the state of one Stryve invoice. The state machine is in
// docs/modules/supplierpay.md and specs/003 data-model.md.
type InvoiceStatus string

const (
	StatusNeedsConnection InvoiceStatus = "needs_connection"
	StatusPreparing       InvoiceStatus = "preparing"
	StatusAwaitingPayment InvoiceStatus = "awaiting_payment"
	StatusPaid            InvoiceStatus = "paid"
	StatusCancelled       InvoiceStatus = "cancelled"
	StatusRefundDue       InvoiceStatus = "refund_due"
	StatusRefunded        InvoiceStatus = "refunded"
)

func AllInvoiceStatuses() []InvoiceStatus {
	return []InvoiceStatus{StatusNeedsConnection, StatusPreparing, StatusAwaitingPayment, StatusPaid, StatusCancelled, StatusRefundDue, StatusRefunded}
}

var transitions = map[InvoiceStatus][]InvoiceStatus{
	StatusNeedsConnection: {StatusPreparing, StatusCancelled},
	StatusPreparing:       {StatusAwaitingPayment, StatusCancelled},
	StatusAwaitingPayment: {StatusPaid, StatusCancelled},
	StatusPaid:            {StatusRefundDue},
	StatusRefundDue:       {StatusRefunded},
}

// CanTransition reports whether the state machine allows from -> to.
func CanTransition(from, to InvoiceStatus) bool {
	for _, next := range transitions[from] {
		if next == to {
			return true
		}
	}
	return false
}

// IsFinal reports a state nothing leaves.
func (s InvoiceStatus) IsFinal() bool { return s == StatusCancelled || s == StatusRefunded }

// Invoice is one Stryve invoice. It holds no personal data.
type Invoice struct {
	ID                int64
	PublicID          string
	SupplierOrgID     int64
	BuyerOrgID        int64
	BuyerBranchID     int64
	OrderID           int64
	ShipmentID        int64
	ConnectionID      int64
	CredentialsVer    *int
	SupplierReference string
	StryveInvoiceID   string
	Amount            money.Amount
	Currency          string
	Status            InvoiceStatus
	CreateAttempts    int
	CreateTimedOutAt  *time.Time
	NextCheckAt       *time.Time
	LastCheckedAt     *time.Time
	PaidAt            *time.Time
	CancelledAt       *time.Time
	CancelRequestedAt *time.Time
	CancelAttempts    int
	LastErrorCode     string
	CreatedAt         time.Time
	UpdatedAt         time.Time
	RefundStatus      string
	RefundAmount      *money.Amount
	RefundReference   string
	RefundMarkedAt    *time.Time
}

// Event sources recorded in invoice_events.
const (
	SourceAccept   = "accept"
	SourceJob      = "job"
	SourceReturn   = "return"
	SourceBuyer    = "buyer"
	SourceSupplier = "supplier"
	SourceAdmin    = "admin"
	SourceERP      = "erp"
)

// NextCheckAt schedules the next background re-check of an unpaid invoice that
// has been awaiting payment since `since`: every 5 minutes for the first hour,
// hourly until 48 hours, daily until 90 days, then never (research R9).
func NextCheckAt(since, now time.Time) (time.Time, bool) {
	age := now.Sub(since)
	switch {
	case age < time.Hour:
		return now.Add(5 * time.Minute), true
	case age < 48*time.Hour:
		return now.Add(time.Hour), true
	case age < 90*24*time.Hour:
		return now.Add(24 * time.Hour), true
	}
	return time.Time{}, false
}

// CreateBackoff is the wait before create attempt n+1 after attempt n failed:
// 1, 5 and 15 minutes, then hourly.
func CreateBackoff(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return time.Minute
	case attempt == 2:
		return 5 * time.Minute
	case attempt == 3:
		return 15 * time.Minute
	}
	return time.Hour
}

// NewSupplierReference builds D24-<shipment number>-<8 random base32 chars>.
// The suffix is generated once, in the acceptance transaction, and never
// changes; it makes the reference unguessable (SEC-006). Characters outside
// [A-Za-z0-9._-] in the shipment number become "-".
func NewSupplierReference(shipmentNumber string) (string, error) {
	var b strings.Builder
	for _, r := range strings.TrimSpace(shipmentNumber) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	if strings.Trim(b.String(), "-") == "" {
		return "", errors.New("supplierpay: shipment number is empty")
	}
	raw := make([]byte, 5)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("supplierpay: reference randomness: %w", err)
	}
	suffix := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	return "D24-" + b.String() + "-" + suffix, nil
}

// NewReturnToken makes the random 128-bit value Stryve's return_url carries.
// Only its SHA-256 is stored.
func NewReturnToken() (token string, hash []byte, err error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, fmt.Errorf("supplierpay: token randomness: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, HashReturnToken(token), nil
}

// HashReturnToken is the stored form of a return token.
func HashReturnToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// ---------------------------------------------------------------------------
// Orders
// ---------------------------------------------------------------------------

// OrderPaymentStatus is the order-level payment_status of a Stryve order.
type OrderPaymentStatus string

const (
	PaymentUnpaid            OrderPaymentStatus = "unpaid"
	PaymentPartiallyPaid     OrderPaymentStatus = "partially_paid"
	PaymentPaid              OrderPaymentStatus = "paid"
	PaymentPartiallyRefunded OrderPaymentStatus = "partially_refunded"
	PaymentRefunded          OrderPaymentStatus = "refunded"
)

// DerivePaymentStatus turns the statuses of an order's invoices into its
// payment_status. Cancelled invoices belong to cancelled shipments and are
// ignored.
func DerivePaymentStatus(invoices []InvoiceStatus) OrderPaymentStatus {
	var n, paid, due, refunded int
	for _, s := range invoices {
		switch s {
		case StatusCancelled:
			continue
		case StatusPaid:
			paid++
		case StatusRefundDue:
			due++
		case StatusRefunded:
			refunded++
		}
		n++
	}
	switch {
	case n == 0:
		return PaymentUnpaid
	case refunded == n:
		return PaymentRefunded
	case due+refunded > 0:
		return PaymentPartiallyRefunded
	case paid == n:
		return PaymentPaid
	case paid > 0:
		return PaymentPartiallyPaid
	}
	return PaymentUnpaid
}

// ---------------------------------------------------------------------------
// Buyer numbers
// ---------------------------------------------------------------------------

// NormalizeMobile reduces an Egyptian mobile number to 01XXXXXXXXX. It accepts
// spaces, dashes, a +20 / 0020 / 20 prefix and Arabic-Indic digits. Only
// 010, 011, 012 and 015 numbers are valid; nothing else is ever sent to Stryve.
func NormalizeMobile(in string) (string, bool) {
	var digits strings.Builder
	for _, r := range strings.TrimSpace(in) {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r >= '٠' && r <= '٩':
			digits.WriteRune('0' + (r - '٠'))
		case r >= '۰' && r <= '۹':
			digits.WriteRune('0' + (r - '۰'))
		case r == ' ', r == '-', r == '(', r == ')', r == ' ':
		case r == '+' && digits.Len() == 0:
		default:
			return "", false
		}
	}
	d := digits.String()
	switch {
	case strings.HasPrefix(d, "0020"):
		d = "0" + d[4:]
	case strings.HasPrefix(d, "20") && len(d) == 12:
		d = "0" + d[2:]
	}
	if len(d) != 11 || d[0] != '0' || d[1] != '1' || !strings.ContainsRune("0125", rune(d[2])) {
		return "", false
	}
	return d, true
}

// MobileSuffix is the only part of a number that may be logged: its last three
// digits. A value too short to hide anything gives "".
func MobileSuffix(mobile string) string {
	if len(mobile) < 8 {
		return ""
	}
	return mobile[len(mobile)-3:]
}

// ---------------------------------------------------------------------------
// Connections and credentials
// ---------------------------------------------------------------------------

// ConnectionStatus is the supplier's own switch.
type ConnectionStatus string

const (
	ConnActive       ConnectionStatus = "active"
	ConnOff          ConnectionStatus = "off"
	ConnDisconnected ConnectionStatus = "disconnected"
)

// CredentialState is the lifecycle of one credential version.
type CredentialState string

const (
	CredPending CredentialState = "pending"
	CredCurrent CredentialState = "current"
	CredRetired CredentialState = "retired"
)

// Column names used in the associated data of every ciphertext.
const (
	ColClientID     = "client_id"
	ColClientSecret = "client_secret"
	ColSigningKey   = "signing_key"
	ColToken        = "token"
)

// CredentialAAD is the associated data of one encrypted credential field:
// supplierpay.connection:<organization_id>:<column>:<credentials_version>.
// It binds a ciphertext to its row, column and version, so copying it
// elsewhere makes it undecryptable.
func CredentialAAD(organizationID int64, column string, version int) []byte {
	return []byte(fmt.Sprintf("supplierpay.connection:%d:%s:%d", organizationID, column, version))
}

// ClientIDHint is the last four characters of a client ID, kept for display so
// a supplier can recognise which account is connected. An ID shorter than eight
// characters would be shown nearly whole, so it gets no hint.
func ClientIDHint(clientID string) string {
	clientID = strings.TrimSpace(clientID)
	if len(clientID) < 8 {
		return ""
	}
	return clientID[len(clientID)-4:]
}

// Connection is a supplier's connection as the UI reads it. It never carries
// credentials or ciphertext.
type Connection struct {
	ID                 int64
	OrganizationID     int64
	Status             ConnectionStatus
	AdminSuspendedAt   *time.Time
	SuspensionReason   map[string]string
	ClientIDHint       string
	ConnectedBy        int64
	ConnectedAt        time.Time
	UpdatedAt          time.Time
	LastOKAt           *time.Time
	LastErrorAt        *time.Time
	LastErrorCode      string
	CredentialsVersion int
	PendingVersion     *int
	PendingEffectiveAt *time.Time
	PendingBy          *int64
	// PendingHint is the last four characters of the pending client ID.
	PendingHint string
	// OpenInvoices counts invoices that are not final.
	OpenInvoices int
}

// UsableForNewInvoices reports whether new invoices may use this connection:
// active and not suspended by an admin. (The platform switch is checked by the
// caller.)
func (c Connection) UsableForNewInvoices() bool {
	return c.Status == ConnActive && c.AdminSuspendedAt == nil
}

// Suspended reports an admin suspension.
func (c Connection) Suspended() bool { return c.AdminSuspendedAt != nil }

// HasPending reports a replace waiting out its hold.
func (c Connection) HasPending() bool { return c.PendingVersion != nil }

// Plain credentials, in memory for one operation only.
type PlainCredentials struct {
	ClientID     string
	ClientSecret string
	SigningKey   string
}

func (PlainCredentials) String() string     { return "supplierpay.PlainCredentials{[redacted]}" }
func (p PlainCredentials) GoString() string { return p.String() }

// Max length of each credential field entered by a supplier.
const MaxCredentialLen = 256
