package supplierpay

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// The module imports no other module. Everything it needs from outside it asks
// for through these small interfaces, and cmd/server adapts the real services
// to them (AGENTS.md rule 5).

// Clock is the module's time source; tests inject a fixed one.
type Clock interface{ Now() time.Time }

// SystemClock reads the wall clock.
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }

// Secretbox encrypts credentials at rest. *secretbox.Box satisfies it.
type Secretbox interface {
	Encrypt(plain, aad []byte) (keyID string, ciphertext []byte, err error)
	Decrypt(keyID string, ciphertext, aad []byte) ([]byte, error)
	ActiveKeyID() string
}

// Errors a StepUpVerifier adapter returns, so the module needs no knowledge of
// the identity module's own error types.
var (
	// ErrWrongPassword: the password did not match.
	ErrWrongPassword = errors.New("supplierpay: wrong password")
	// ErrAccountLocked: the account is locked out and nothing was checked.
	ErrAccountLocked = errors.New("supplierpay: account locked")
)

// StepUpVerifier re-checks who is acting before a payout-destination change
// (research R16). The adapter in cmd/server is built on identity.Service:
// VerifyPassword, GetMFAStatus and VerifyMFA.
type StepUpVerifier interface {
	// MFAEnabled reports whether the user has a second factor switched on.
	MFAEnabled(ctx context.Context, userID int64) (bool, error)
	// VerifyPassword checks the user's current password and counts a failure
	// toward the account lockout. It returns ErrWrongPassword for a wrong
	// password and ErrAccountLocked while the account is locked.
	VerifyPassword(ctx context.Context, userID int64, password string) error
	// VerifyMFA checks a TOTP or recovery code. It returns ErrAccountLocked while
	// second-factor checks are locked.
	VerifyMFA(ctx context.Context, userID int64, code string) (bool, error)
}

// Person is someone the module needs to tell.
type Person struct {
	UserID int64
	Email  string
}

// Directory finds the people to alert.
type Directory interface {
	// MembersWith returns the active members of an organization who hold a
	// permission (organization owners included).
	MembersWith(ctx context.Context, organizationID int64, permission string) ([]Person, error)
}

// Event names a notification this module sends. The registry in the
// notifications module defines the bilingual text for each (registry_supplierpay.go).
type Event string

const (
	EventPaymentOpened     Event = "supplierpay.payment_opened"
	EventPaid              Event = "supplierpay.paid"
	EventInvoiceCancelled  Event = "supplierpay.invoice_cancelled"
	EventRefundDue         Event = "supplierpay.refund_due"
	EventRefunded          Event = "supplierpay.refunded"
	EventConnectionChanged Event = "supplierpay.connection_changed"
	EventConnectionFailing Event = "supplierpay.connection_failing"
	EventRefundDisputed    Event = "supplierpay.refund_disputed"
)

// Notice is one notification to one person. Vars hold order and shipment
// numbers, amounts and plain words only: never a credential, a token, a Stryve
// link or a mobile number. The adapter renders the event's bilingual text, writes
// the in-app notification and, when Email is set, sends the same text by email.
type Notice struct {
	Event          Event
	UserID         int64
	OrganizationID int64
	// Permission overrides the event's default required permission, for events
	// with two audiences (a buyer and a supplier see the same "paid" event).
	Permission string
	Email      string
	Vars       map[string]string
}

// Notifier delivers notices. A failure to deliver never fails the action it
// reports: the service logs it and carries on.
type Notifier interface {
	Notify(ctx context.Context, n Notice) error
}

// ShipmentInfo is what the module needs to know about a shipment when it is
// accepted (US2). It carries no buyer contact data.
type ShipmentInfo struct {
	ActorUserID    int64
	ShipmentID     int64
	ShipmentNumber string
	OrderID        int64
	SupplierOrgID  int64
	BuyerOrgID     int64
	BuyerBranchID  int64
	TotalAmount    money.Amount
	PaymentMethod  string
}

// ShipmentReader reads a shipment inside the transaction that accepts it, so
// the invoice is created from the same rows the acceptance committed.
type ShipmentReader interface {
	ReadShipment(ctx context.Context, tx pgx.Tx, shipmentID int64) (ShipmentInfo, error)
}
