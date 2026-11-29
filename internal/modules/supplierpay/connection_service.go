package supplierpay

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

// PermManage is the permission that connects, replaces and disconnects the
// supplier's Stryve account. The alerts about those changes go to its holders.
const PermManage = "vendor.payment_integration.manage"

const (
	stepUpFailureLimit  = 5
	stepUpWindow        = 15 * time.Minute
	attemptLimit        = 5
	attemptWindow       = 10 * time.Minute
	notifyDeliveryLimit = 20 * time.Second
)

// Actor is the signed-in user making a change, taken from the session and
// never from a submitted field.
type Actor struct {
	UserID         int64
	OrganizationID int64
}

// StepUp is what the form submits to prove who is acting.
type StepUp struct {
	CurrentPassword string
	TOTPCode        string
}

// SubmitInput is the connect/replace form.
type SubmitInput struct {
	Credentials PlainCredentials
	StepUp      StepUp
}

// SubmitKind says what a submission did.
type SubmitKind string

const (
	SubmitConnected        SubmitKind = "connected"
	SubmitReplaceRequested SubmitKind = "replace_requested"
	changePendingCancelled            = "pending_cancelled"
	changePendingApplied              = "pending_applied"
	changeDisconnected                = "disconnected"
	changeSwitchedOn                  = "switched_on"
	changeSwitchedOff                 = "switched_off"
)

// SubmitResult is the outcome of a submission.
type SubmitResult struct {
	Kind SubmitKind
	// EffectiveAt is when a replacement takes effect (SubmitReplaceRequested).
	EffectiveAt *time.Time
}

// DisconnectInput is the disconnect form.
type DisconnectInput struct {
	StepUp       StepUp
	CancelUnpaid bool
}

// ConnectionDeps are the collaborators of a ConnectionService.
type ConnectionDeps struct {
	Repo      ConnectionRepository
	Callbacks CallbackRepository
	Jobs      JobsRepository
	Box       Secretbox
	Client    stryve.Client
	StepUp    StepUpVerifier
	Notifier  Notifier
	Dir       Directory
	Clock     Clock
	Log       *slog.Logger
}

// ConnectionService runs the supplier's connection lifecycle: connect, replace
// with a 24 hour hold, cancel, switch off and on, disconnect (research R16).
type ConnectionService struct {
	ConnectionDeps
	vault    *Vault
	Invoices *InvoiceService
}

// NewConnectionService builds the service.
func NewConnectionService(d ConnectionDeps) *ConnectionService {
	if d.Clock == nil {
		d.Clock = SystemClock{}
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &ConnectionService{ConnectionDeps: d, vault: NewVault(d.Box, d.Repo)}
}

// Vault exposes the credential vault to the other services of the module.
func (s *ConnectionService) Vault() *Vault { return s.vault }

// Status returns the supplier's connection without any secret, or nil when it
// has never connected.
func (s *ConnectionService) Status(ctx context.Context, organizationID int64) (*Connection, error) {
	c, err := s.Repo.GetConnection(ctx, organizationID)
	if errors.Is(err, ErrNoConnection) {
		return nil, nil
	}
	return c, err
}

// RequiresCode reports whether the user must supply a second-factor code with a
// payout change. When it cannot tell, it says yes: the confirmation itself
// decides, and a form that asks for a code never lets anything through.
func (s *ConnectionService) RequiresCode(ctx context.Context, userID int64) bool {
	on, err := s.StepUp.MFAEnabled(ctx, userID)
	return err != nil || on
}

// Submit connects Stryve for the first time (or again after a disconnect), or
// replaces the credentials of an existing connection. A replacement is saved as
// pending and takes effect after PendingHold; until then new invoices keep using
// the old credentials.
//
// The order matters: attempt limit, then step-up, then the live test, then the
// write. Nothing reaches Stryve for someone who has not re-confirmed their
// identity, and nothing is saved unless Stryve verified the credentials.
func (s *ConnectionService) Submit(ctx context.Context, actor Actor, in SubmitInput) (SubmitResult, error) {
	creds, err := Normalise(in.Credentials)
	if err != nil {
		return SubmitResult{}, err
	}
	conn, err := s.Status(ctx, actor.OrganizationID)
	if err != nil {
		return SubmitResult{}, err
	}
	if conn != nil && conn.Suspended() {
		return SubmitResult{}, ErrSuspended
	}
	if conn != nil && conn.HasPending() {
		return SubmitResult{}, ErrPendingExists
	}
	now := s.Clock.Now()
	if err := s.checkAttempts(ctx, actor, now); err != nil {
		return SubmitResult{}, err
	}
	if err := s.confirm(ctx, actor, in.StepUp, now); err != nil {
		return SubmitResult{}, err
	}

	probe, err := Probe(ctx, s.Client, creds)
	if err != nil {
		s.recordFailure(ctx, actor, probeReason(err))
		return SubmitResult{}, err
	}

	version := 1
	if conn != nil {
		version = conn.CredentialsVersion + 1
	}
	sealed, err := s.vault.Seal(actor.OrganizationID, version, creds)
	if err != nil {
		return SubmitResult{}, apperr.Internal(err)
	}
	if err := s.vault.SealToken(actor.OrganizationID, &sealed, probe.Token); err != nil {
		sealed.TokenEnc, sealed.TokenKeyID, sealed.TokenExpiresAt = nil, "", nil // the token is only a cache
	}

	if conn == nil {
		audit := s.audit(actor, AuditConnect, map[string]any{"version": version, "hint": sealed.ClientIDHint, "status": string(ConnActive), "outcome": "success"})
		if err := s.Repo.CreateConnection(ctx, NewConnection{
			OrganizationID: actor.OrganizationID, ActorUserID: actor.UserID, Sealed: sealed, Audit: audit,
		}); err != nil {
			return SubmitResult{}, err
		}
		s.notifyChange(ctx, actor.OrganizationID, SubmitConnected, nil)
		return SubmitResult{Kind: SubmitConnected}, nil
	}

	effective := now.Add(PendingHold)
	audit := s.audit(actor, AuditReplaceRequested, map[string]any{
		"version": version, "hint": sealed.ClientIDHint, "effective_at": effective.Format(time.RFC3339), "outcome": "success",
	})
	if err := s.Repo.StagePending(ctx, StagePending{
		OrganizationID: actor.OrganizationID, ActorUserID: actor.UserID, Sealed: sealed, EffectiveAt: effective, Audit: audit,
	}); err != nil {
		return SubmitResult{}, err
	}
	s.notifyChange(ctx, actor.OrganizationID, SubmitReplaceRequested, &effective)
	return SubmitResult{Kind: SubmitReplaceRequested, EffectiveAt: &effective}, nil
}

// CancelPending cancels a replacement that is still waiting. It needs no
// step-up: it only keeps the current destination.
func (s *ConnectionService) CancelPending(ctx context.Context, actor Actor) error {
	a := s.audit(actor, AuditPendingCancelled, map[string]any{"outcome": "success"})
	if err := s.Repo.CancelPending(ctx, actor.OrganizationID, a); err != nil {
		return err
	}
	s.notifyChange(ctx, actor.OrganizationID, SubmitKind(changePendingCancelled), nil)
	return nil
}

// Toggle switches the connection between active and off. Off only stops new
// checkouts; invoices that already exist keep working.
func (s *ConnectionService) Toggle(ctx context.Context, actor Actor) (ConnectionStatus, error) {
	conn, err := s.Status(ctx, actor.OrganizationID)
	if err != nil {
		return "", err
	}
	if conn == nil || conn.Status == ConnDisconnected {
		return "", ErrNotConnected
	}
	to, change := ConnOff, changeSwitchedOff
	if conn.Status == ConnOff {
		to, change = ConnActive, changeSwitchedOn
	}
	a := s.audit(actor, AuditToggled, map[string]any{"from": string(conn.Status), "to": string(to), "outcome": "success"})
	if err := s.Repo.SetStatus(ctx, actor.OrganizationID, to, a); err != nil {
		return "", err
	}
	s.notifyChange(ctx, actor.OrganizationID, SubmitKind(change), nil)
	return to, nil
}

// Disconnect stops using the supplier's Stryve account. It needs step-up like
// any payout change, and is refused while unpaid invoices are open unless the
// supplier chose to cancel them.
func (s *ConnectionService) Disconnect(ctx context.Context, actor Actor, in DisconnectInput) (DisconnectResult, error) {
	conn, err := s.Status(ctx, actor.OrganizationID)
	if err != nil {
		return DisconnectResult{}, err
	}
	if conn == nil || conn.Status == ConnDisconnected {
		return DisconnectResult{}, ErrNotConnected
	}
	if err := s.confirm(ctx, actor, in.StepUp, s.Clock.Now()); err != nil {
		return DisconnectResult{}, err
	}
	a := s.audit(actor, AuditDisconnected, map[string]any{"from": string(conn.Status), "cancel_unpaid": in.CancelUnpaid, "outcome": "success"})
	res, err := s.Repo.Disconnect(ctx, DisconnectRequest{
		OrganizationID: actor.OrganizationID, ActorUserID: actor.UserID, CancelUnpaid: in.CancelUnpaid, Audit: a,
	})
	if err != nil {
		return DisconnectResult{}, err
	}
	s.notifyChange(ctx, actor.OrganizationID, SubmitKind(changeDisconnected), nil)
	return res, nil
}

// PromoteDue is the promote-pending job body: it applies every replacement
// whose hold has ended and alerts the supplier's managers.
func (s *ConnectionService) PromoteDue(ctx context.Context) (int, error) {
	promoted, err := s.Jobs.PromoteDue(ctx, s.Clock.Now())
	for _, p := range promoted {
		s.notifyChange(ctx, p.OrganizationID, SubmitKind(changePendingApplied), nil)
	}
	return len(promoted), err
}

// PurgeCredentials is the purge job body.
func (s *ConnectionService) PurgeCredentials(ctx context.Context) (PurgeResult, error) {
	return s.Jobs.PurgeCredentials(ctx)
}

// ---------------------------------------------------------------------------
// Step-up and limits
// ---------------------------------------------------------------------------

// confirm re-checks who is acting: the current password and, when the user has
// a second factor, a current code. Five failures in 15 minutes lock the form for
// the rest of that window; while locked nothing is checked or counted.
func (s *ConnectionService) confirm(ctx context.Context, actor Actor, in StepUp, now time.Time) error {
	q := AuditCount{ActorUserID: actor.UserID, Actions: []string{AuditStepUpFailed}, Since: now.Add(-stepUpWindow)}
	failures, err := s.Repo.CountAudit(ctx, q)
	if err != nil {
		return apperr.Internal(err)
	}
	if failures >= stepUpFailureLimit {
		return ErrStepUpLocked
	}
	if err := s.StepUp.VerifyPassword(ctx, actor.UserID, in.CurrentPassword); err != nil {
		switch {
		case errors.Is(err, ErrWrongPassword):
			s.recordStepUpFailure(ctx, actor, "password")
			return ErrStepUpPassword
		case errors.Is(err, ErrAccountLocked):
			return ErrStepUpLocked
		}
		return apperr.Internal(err)
	}
	mfa, err := s.StepUp.MFAEnabled(ctx, actor.UserID)
	if err != nil {
		return apperr.Internal(err)
	}
	if !mfa {
		return nil
	}
	ok := false
	if in.TOTPCode != "" {
		ok, err = s.StepUp.VerifyMFA(ctx, actor.UserID, in.TOTPCode)
		if err != nil {
			if errors.Is(err, ErrAccountLocked) {
				return ErrStepUpLocked
			}
			return apperr.Internal(err)
		}
	}
	if !ok {
		s.recordStepUpFailure(ctx, actor, "totp")
		return ErrStepUpCode
	}
	return nil
}

func (s *ConnectionService) checkAttempts(ctx context.Context, actor Actor, now time.Time) error {
	n, err := s.Repo.CountAudit(ctx, AuditCount{
		OrganizationID: actor.OrganizationID,
		Actions:        []string{AuditConnect, AuditReplaceRequested, AuditAttemptFailed},
		Since:          now.Add(-attemptWindow),
	})
	if err != nil {
		return apperr.Internal(err)
	}
	if n >= attemptLimit {
		return ErrAttemptsLimited
	}
	return nil
}

func (s *ConnectionService) recordStepUpFailure(ctx context.Context, actor Actor, reason string) {
	s.recordAudit(ctx, s.audit(actor, AuditStepUpFailed, map[string]any{"outcome": "failed", "reason": reason}))
}

func (s *ConnectionService) recordFailure(ctx context.Context, actor Actor, reason string) {
	s.recordAudit(ctx, s.audit(actor, AuditAttemptFailed, map[string]any{"outcome": "failed", "reason": reason}))
}

func (s *ConnectionService) recordAudit(ctx context.Context, a Audit) {
	if err := s.Repo.RecordAudit(ctx, a); err != nil {
		s.Log.WarnContext(ctx, "supplierpay: audit write failed", "action", a.Action, "error", err)
	}
}

func probeReason(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Code
	}
	return "error"
}

func (s *ConnectionService) audit(actor Actor, action string, after map[string]any) Audit {
	return Audit{
		OrganizationID: actor.OrganizationID, ActorUserID: actor.UserID, Action: action,
		EntityType: "supplierpay_connection", EntityID: strconv.FormatInt(actor.OrganizationID, 10), After: after,
	}
}

// ---------------------------------------------------------------------------
// Alerts
// ---------------------------------------------------------------------------

var changeKeys = map[SubmitKind]string{
	SubmitConnected:                    "supplierpay.change.connected",
	SubmitReplaceRequested:             "supplierpay.change.replace_requested",
	SubmitKind(changePendingCancelled): "supplierpay.change.pending_cancelled",
	SubmitKind(changePendingApplied):   "supplierpay.change.pending_applied",
	SubmitKind(changeDisconnected):     "supplierpay.change.disconnected",
	SubmitKind(changeSwitchedOn):       "supplierpay.change.switched_on",
	SubmitKind(changeSwitchedOff):      "supplierpay.change.switched_off",
}

// notifyChange tells every manager of the supplier, in the app and by email,
// that the payout account changed. A failure to deliver is logged and never
// undoes or blocks the change.
func (s *ConnectionService) notifyChange(ctx context.Context, organizationID int64, kind SubmitKind, effective *time.Time) {
	key, ok := changeKeys[kind]
	if !ok || s.Notifier == nil || s.Dir == nil {
		return
	}
	people, err := s.Dir.MembersWith(ctx, organizationID, PermManage)
	if err != nil {
		s.Log.WarnContext(ctx, "supplierpay: cannot list managers to alert", "organization_id", organizationID, "error", err)
		return
	}
	// A local alias: i18n.T takes a runtime key, which go vet would read as a
	// non-constant format string.
	tr := i18n.T
	vars := map[string]string{
		"change_ar": tr(i18n.AR, key),
		"change_en": tr(i18n.EN, key),
		"detail_ar": "", "detail_en": "",
	}
	if effective != nil {
		stamp := cairoStamp(*effective)
		vars["detail_ar"] = tr(i18n.AR, "supplierpay.change.effective_at", stamp)
		vars["detail_en"] = tr(i18n.EN, "supplierpay.change.effective_at", stamp)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), notifyDeliveryLimit)
	defer cancel()
	for _, p := range people {
		n := Notice{Event: EventConnectionChanged, UserID: p.UserID, OrganizationID: organizationID, Email: p.Email, Vars: vars}
		if err := s.Notifier.Notify(ctx, n); err != nil {
			s.Log.WarnContext(ctx, "supplierpay: alert not delivered", "organization_id", organizationID, "user_id", p.UserID, "error", err)
		}
	}
}

func cairoStamp(t time.Time) string {
	loc, err := time.LoadLocation("Africa/Cairo")
	if err != nil {
		loc = time.UTC
	}
	return t.In(loc).Format("2006-01-02 15:04")
}
