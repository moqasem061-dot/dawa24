package stryve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// Code is our own error code for a failed Stryve call. Stryve's response text
// is never carried into an error, a log line or a page.
type Code string

const (
	// CodeUnavailable: timeout, connection failure, 5xx, breaker open.
	CodeUnavailable Code = "stryve_unavailable"
	// CodeCredentialsRejected: Stryve refused the client ID/secret (400/401 on token).
	CodeCredentialsRejected Code = "credentials_rejected"
	// CodeSignatureRejected: Stryve refused the request signature (403).
	CodeSignatureRejected Code = "signature_rejected"
	// CodeRateLimited: Stryve answered 429 or our local limiter refused the call.
	CodeRateLimited Code = "rate_limited"
	// CodeUnexpected: anything else, including success != true and non-JSON bodies.
	CodeUnexpected Code = "unexpected_response"
	// CodeNotFound: a JSON answer that says the invoice or reference does not
	// exist. Only the connection probe treats it as a pass.
	CodeNotFound Code = "not_found"
)

// Error is the only error type the client returns for a failed call.
type Error struct {
	Code Code
	// TimedOut distinguishes uncertain create outcomes from a definite HTTP failure.
	TimedOut bool
	// Status is the HTTP status Stryve answered with, or 0 when there was none.
	Status int
	// RetryAfter is set for CodeRateLimited when a wait time is known.
	RetryAfter time.Duration
}

func (e *Error) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("stryve: %s (http %d)", e.Code, e.Status)
	}
	return "stryve: " + string(e.Code)
}

// CodeOf returns the Code of err, or "" when err is not a *Error.
func CodeOf(err error) Code {
	var se *Error
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

// Token is a Stryve access token. It is a secret.
type Token struct {
	AccessToken string
	ExpiresAt   time.Time
}

// Credentials are one supplier's Stryve credentials as plaintext, held in
// memory for the duration of one operation only. Printing or logging a value
// of this type shows no secret.
type Credentials struct {
	// ConnectionID keys the per-connection limiter and breaker. Zero means no
	// per-connection state (used by the connection probe before a row exists).
	ConnectionID int64
	ClientID     string
	ClientSecret string
	SigningKey   string
	// AccessToken is a cached token. Empty means the client asks for one.
	AccessToken string
	// TokenExpiresAt is when AccessToken expires; a token within a day of
	// expiry is replaced before use. Zero means unknown.
	TokenExpiresAt time.Time
	// OnToken, when set, is called whenever the client obtained a new token so
	// the caller can store it (encrypted). It must not log the token.
	OnToken func(Token)
}

func (c Credentials) String() string   { return "stryve.Credentials{[redacted]}" }
func (c Credentials) GoString() string { return c.String() }

// LogValue redacts the credentials for slog.
func (c Credentials) LogValue() slog.Value { return slog.StringValue("[redacted]") }

// Priority says who asked for a call. Buyer-initiated calls may use the budget
// that is reserved for them; background jobs may not.
type Priority int

const (
	Background Priority = iota
	BuyerInitiated
)

type priorityKey struct{}

// WithPriority marks calls made with ctx.
func WithPriority(ctx context.Context, p Priority) context.Context {
	return context.WithValue(ctx, priorityKey{}, p)
}

func priorityFrom(ctx context.Context) Priority {
	p, _ := ctx.Value(priorityKey{}).(Priority)
	return p
}

// InvoiceStatus is the status Stryve reports for an invoice.
type InvoiceStatus string

// Statuses from Stryve's supplier-integration docs. Only StatusPaid means paid.
const (
	StatusPaid              InvoiceStatus = "paid"
	StatusPending           InvoiceStatus = "pending"
	StatusOverdue           InvoiceStatus = "overdue"
	StatusProcessing        InvoiceStatus = "processing"
	StatusWaitingSettlement InvoiceStatus = "waiting_settlement"
	StatusPartiallyPaid     InvoiceStatus = "partially_paid"
	StatusRejected          InvoiceStatus = "rejected"
	StatusCancelled         InvoiceStatus = "cancelled"
)

// Known reports whether s is a status Stryve documents.
func (s InvoiceStatus) Known() bool {
	switch s {
	case StatusPaid, StatusPending, StatusOverdue, StatusProcessing, StatusWaitingSettlement,
		StatusPartiallyPaid, StatusRejected, StatusCancelled:
		return true
	}
	return false
}

// Payable reports whether the buyer may still pay an invoice in status s.
func (s InvoiceStatus) Payable() bool {
	return s == StatusPending || s == StatusOverdue || s == StatusPartiallyPaid
}

// ErrAlreadyRegistered is returned by SignupLink when Stryve says the number
// already has an account.
var ErrAlreadyRegistered = errors.New("stryve: number already registered")

// CreateInvoiceRequest is the input of CreateInvoice. The mobile number is
// deliberately absent: the invoice is created at acceptance, before the buyer's
// number is looked up (research R10).
type CreateInvoiceRequest struct {
	SupplierReference string
	Amount            money.Amount
	Description       string
	ReturnURL         string
}

// CreateInvoiceResult is Stryve's answer to a create.
type CreateInvoiceResult struct {
	InvoiceID   string
	RedirectURL string
	// Reused is true when Stryve returned an existing payable invoice for the
	// same supplier_reference (a retry after an uncertain create).
	Reused bool
}

// InvoiceRef identifies an invoice for status or cancel calls. InvoiceID is
// preferred; SupplierReference is used to look an invoice up before adoption.
type InvoiceRef struct {
	InvoiceID         string
	SupplierReference string
}

// StatusResult is Stryve's answer to check-status. Status may be a value other
// than paid or pending; callers treat unknown values as "no change".
type StatusResult struct {
	InvoiceID         string
	Status            InvoiceStatus
	SupplierReference string
	RedirectURL       string
	// Amount is Stryve's invoice amount when the answer carries one. Callers
	// compare it with their own amount; HasAmount is false when absent.
	Amount    money.Amount
	HasAmount bool
}

// CancelResult is Stryve's answer to cancel. Only Success is documented; the
// caller must confirm a cancel with a follow-up CheckStatus (research R18).
type CancelResult struct {
	InvoiceID string
	Status    InvoiceStatus
}

// Client is everything Dawa24 does with Stryve. Modules depend on this
// interface; tests use package fake.
type Client interface {
	Token(ctx context.Context, cred Credentials) (Token, error)
	CreateInvoice(ctx context.Context, cred Credentials, req CreateInvoiceRequest) (CreateInvoiceResult, error)
	CheckStatus(ctx context.Context, cred Credentials, ref InvoiceRef) (StatusResult, error)
	CancelInvoice(ctx context.Context, cred Credentials, ref InvoiceRef) (CancelResult, error)
	// CheckNumber asks whether a mobile number belongs to a Stryve user.
	CheckNumber(ctx context.Context, cred Credentials, mobile string) (isUser bool, err error)
	// SignupLink returns Stryve's sign-up URL for a number. The caller must
	// validate its host before showing it.
	SignupLink(ctx context.Context, cred Credentials, mobile string) (url string, err error)
}
