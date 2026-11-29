package supplierpay

import (
	"context"
	"time"
)

// Audit is one row of platform.audit_log that a repository writes in the same
// transaction as the change it describes. Before and After hold plain facts
// (ids, versions, hints, outcomes). They must never hold a credential,
// ciphertext, token or mobile number.
type Audit struct {
	OrganizationID int64
	ActorUserID    int64
	// ActorKind is "user" (the default) or "system" for background jobs.
	ActorKind  string
	Action     string
	EntityType string
	EntityID   string
	Before     map[string]any
	After      map[string]any
}

// Audit actions of the connection lifecycle.
const (
	AuditConnect          = "supplierpay.connection.connect"
	AuditReplaceRequested = "supplierpay.connection.replace_requested"
	AuditPendingCancelled = "supplierpay.connection.pending_cancelled"
	AuditPendingApplied   = "supplierpay.connection.pending_applied"
	AuditToggled          = "supplierpay.connection.toggled"
	AuditDisconnected     = "supplierpay.connection.disconnected"
	AuditAttemptFailed    = "supplierpay.connection.attempt_failed"
	AuditStepUpFailed     = "supplierpay.connection.stepup_failed"
)

// SealedCredentials is one credential version as stored: every secret already
// encrypted. The repository never sees plaintext.
type SealedCredentials struct {
	Version         int
	KeyID           string
	ClientIDEnc     []byte
	ClientSecretEnc []byte
	SigningKeyEnc   []byte
	ClientIDHint    string
	// The cached access token, sealed under its own key id.
	TokenEnc       []byte
	TokenKeyID     string
	TokenExpiresAt *time.Time
}

// NewConnection creates a first connection. Sealed
// carries the version the secrets were sealed for; the repository refuses the
// write unless it is the next version.
type NewConnection struct {
	OrganizationID int64
	ActorUserID    int64
	Sealed         SealedCredentials
	Audit          Audit
}

// StagePending stores a replacement that waits out its hold.
type StagePending struct {
	OrganizationID int64
	ActorUserID    int64
	Sealed         SealedCredentials
	EffectiveAt    time.Time
	Audit          Audit
}

// DisconnectRequest asks to disconnect a connection.
type DisconnectRequest struct {
	OrganizationID int64
	ActorUserID    int64
	// CancelUnpaid also cancels the supplier's unpaid invoices. Without it,
	// open unpaid invoices make the disconnect fail with ErrOpenInvoices.
	CancelUnpaid bool
	Audit        Audit
}

// DisconnectResult reports what a disconnect did.
type DisconnectResult struct {
	// CancelRequested counts invoices flagged for cancellation at Stryve.
	CancelRequested int
}

// AuditCount asks how many audit rows match, for the lockout and rate limits.
type AuditCount struct {
	OrganizationID int64 // 0 = any
	ActorUserID    int64 // 0 = any
	Actions        []string
	Since          time.Time
}

// Promotion is one pending replacement that took effect.
type Promotion struct {
	OrganizationID int64
	ConnectionID   int64
	Version        int
	RequestedBy    int64
}

// PurgeResult counts what the purge job destroyed.
type PurgeResult struct {
	RetiredVersions int
	Disconnected    int
}

// ConnectionRepository is the tenant-scoped side of the connection: every
// method runs in db.InTx / db.InReadTx under the supplier's own tenant.
type ConnectionRepository interface {
	// GetConnection returns ErrNoConnection when the organization has none.
	GetConnection(ctx context.Context, organizationID int64) (*Connection, error)
	// CreateConnection inserts the first connection as active. Existing connections
	// must use StagePending, including after a disconnect.
	CreateConnection(ctx context.Context, in NewConnection) error
	// StagePending stores Sealed as the pending version. ErrPendingExists when
	// one is waiting; ErrSuspended while an admin has the connection frozen.
	StagePending(ctx context.Context, in StagePending) error
	// CancelPending deletes the waiting version. ErrNoPending when none.
	CancelPending(ctx context.Context, organizationID int64, a Audit) error
	// SetStatus switches between active and off.
	SetStatus(ctx context.Context, organizationID int64, to ConnectionStatus, a Audit) error
	// Disconnect marks the connection disconnected and drops a pending version.
	Disconnect(ctx context.Context, in DisconnectRequest) (DisconnectResult, error)
	// LoadCredentials returns one stored version, still sealed.
	LoadCredentials(ctx context.Context, organizationID int64, version int) (*SealedCredentials, error)
	// SaveToken stores a freshly obtained access token for a version.
	SaveToken(ctx context.Context, organizationID int64, version int, tokenEnc []byte, tokenKeyID string, expiresAt time.Time) error
	// MarkOK and MarkError record the outcome of a call to Stryve.
	MarkOK(ctx context.Context, organizationID int64, at time.Time) error
	MarkError(ctx context.Context, organizationID int64, code string, at time.Time) error
	// CountAudit counts audit rows, for the step-up lockout and the attempt limit.
	CountAudit(ctx context.Context, q AuditCount) (int, error)
	// RecordAudit writes an audit row on its own (failed attempts change nothing else).
	RecordAudit(ctx context.Context, a Audit) error
}

// JobsRepository is the system-wide side used by background jobs. Its
// implementation is one of the two places allowed to use database.AsSystem.
type JobsRepository interface {
	// PromoteDue makes every pending version whose hold has ended current,
	// skipping suspended connections.
	PromoteDue(ctx context.Context, now time.Time) ([]Promotion, error)
	// PurgeCredentials destroys retired versions no invoice still needs, and
	// every version of a disconnected connection once no invoice needs it.
	PurgeCredentials(ctx context.Context) (PurgeResult, error)
}
