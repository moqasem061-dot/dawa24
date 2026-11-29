package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
)

const (
	canaryID     = "canary-client-id-9f3a"
	canarySecret = "canary-client-secret-77c1"
	canaryKey    = "canary-signing-key-b5d2"
)

type stepUp struct{}

func (stepUp) MFAEnabled(context.Context, int64) (bool, error)        { return false, nil }
func (stepUp) VerifyPassword(context.Context, int64, string) error    { return nil }
func (stepUp) VerifyMFA(context.Context, int64, string) (bool, error) { return true, nil }

type notices struct {
	mu sync.Mutex
	n  []supplierpay.Notice
}

func (c *notices) Notify(_ context.Context, n supplierpay.Notice) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n = append(c.n, n)
	return nil
}

type people []supplierpay.Person

func (p people) MembersWith(context.Context, int64, string) ([]supplierpay.Person, error) {
	return p, nil
}

type lifecycle struct {
	svc    *supplierpay.ConnectionService
	repo   *Repository
	jobs   *JobsRepository
	db     *database.DB
	fx     *fixture
	srv    *fake.Server
	box    *secretbox.Box
	notice *notices
	actor  supplierpay.Actor
}

func newLifecycle(t *testing.T) *lifecycle {
	t.Helper()
	db := testDB(t)
	fx := seedFixture(t, db)
	srv := fake.New(fake.Account{ClientID: canaryID, ClientSecret: canarySecret, SigningKey: canaryKey})
	t.Cleanup(srv.Close)
	client, err := stryve.New(stryve.Config{BaseURL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, _ := secretbox.New(map[string][]byte{"v1": key}, "v1")
	repo, jobs := NewRepository(db), NewJobsRepository(db)
	n := &notices{}
	svc := supplierpay.NewConnectionService(supplierpay.ConnectionDeps{
		Repo: repo, Jobs: jobs, Box: box, Client: client, StepUp: stepUp{}, Notifier: n,
		Dir: people{{UserID: fx.SupplierUser, Email: "me@example.test"}},
	})
	return &lifecycle{svc: svc, repo: repo, jobs: jobs, db: db, fx: fx, srv: srv, box: box, notice: n,
		actor: supplierpay.Actor{UserID: fx.SupplierUser, OrganizationID: fx.SupplierOrg}}
}

// ctx is the supplier's own tenant, as the HTTP layer sets it.
func (l *lifecycle) ctx() context.Context {
	return database.WithTenant(context.Background(), l.fx.SupplierOrg)
}

func (l *lifecycle) input(id, secret, key string) supplierpay.SubmitInput {
	return supplierpay.SubmitInput{
		Credentials: supplierpay.PlainCredentials{ClientID: id, ClientSecret: secret, SigningKey: key},
		StepUp:      supplierpay.StepUp{CurrentPassword: "x"},
	}
}

func (l *lifecycle) scalar(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	err := l.db.InReadTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, sql, args...).Scan(&n)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func TestConnectionLifecycleAgainstPostgres(t *testing.T) {
	l := newLifecycle(t)
	ctx := l.ctx()

	// First connect: active now, version 1, ciphertext in the database.
	if res, err := l.svc.Submit(ctx, l.actor, l.input(canaryID, canarySecret, canaryKey)); err != nil || res.Kind != supplierpay.SubmitConnected {
		t.Fatalf("connect = %+v, %v", res, err)
	}
	c, err := l.svc.Status(ctx, l.fx.SupplierOrg)
	if err != nil || c == nil || c.Status != supplierpay.ConnActive || c.CredentialsVersion != 1 || c.ClientIDHint != "9f3a" {
		t.Fatalf("status = %+v, %v", c, err)
	}
	var enc []byte
	if err := l.db.InReadTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT client_secret_enc FROM supplierpay.credential_versions WHERE organization_id = $1 AND version = 1`, l.fx.SupplierOrg).Scan(&enc)
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), canarySecret) || len(enc) == 0 {
		t.Fatal("the secret is stored in plaintext or not at all")
	}
	// A second connect while connected is a replacement, never a second row.
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.connections WHERE organization_id = $1`, l.fx.SupplierOrg); n != 1 {
		t.Fatalf("connections = %d", n)
	}
	// The vault opens it for the supplier's own tenant, and refuses a cross-tenant read.
	vault := l.svc.Vault()
	cred, err := vault.Open(ctx, c.ID, l.fx.SupplierOrg, 1)
	if err != nil || cred.ClientSecret != canarySecret || cred.AccessToken == "" {
		t.Fatalf("Open = %v", err)
	}
	if _, err := vault.Open(database.WithTenant(context.Background(), l.fx.OtherOrg), c.ID, l.fx.SupplierOrg, 1); !errors.Is(err, supplierpay.ErrNoConnection) {
		t.Fatalf("another organization read the credentials: %v", err)
	}
	// Moving the ciphertext to another row or column makes it unreadable.
	sealed, _ := l.repo.LoadCredentials(ctx, l.fx.SupplierOrg, 1)
	if _, err := l.box.Decrypt(sealed.KeyID, sealed.ClientSecretEnc, supplierpay.CredentialAAD(l.fx.SupplierOrg, supplierpay.ColSigningKey, 1)); err == nil {
		t.Fatal("ciphertext opened under another column")
	}
	// A refreshed token is stored sealed.
	cred.OnToken(stryve.Token{AccessToken: "fresh-token-value", ExpiresAt: time.Now().Add(time.Hour)})
	reopened, err := vault.Open(ctx, c.ID, l.fx.SupplierOrg, 1)
	if err != nil || reopened.AccessToken != "fresh-token-value" {
		t.Fatalf("token cache = %q, %v", reopened.AccessToken, err)
	}

	// Replace: pending, the current version is untouched.
	l.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"})
	res, err := l.svc.Submit(ctx, l.actor, l.input("second-client-id-0001", "s2", "k2"))
	if err != nil || res.Kind != supplierpay.SubmitReplaceRequested {
		t.Fatalf("replace = %+v, %v", res, err)
	}
	c, _ = l.svc.Status(ctx, l.fx.SupplierOrg)
	if c.CredentialsVersion != 1 || !c.HasPending() || *c.PendingVersion != 2 || c.PendingHint != "0001" {
		t.Fatalf("after replace: %+v", c)
	}
	if _, err := l.svc.Submit(ctx, l.actor, l.input("second-client-id-0001", "s2", "k2")); !errors.Is(err, supplierpay.ErrPendingExists) {
		t.Fatalf("second replace: %v", err)
	}
	// Cancel, then replace again, then let the hold pass.
	if err := l.svc.CancelPending(ctx, l.actor); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.credential_versions WHERE organization_id = $1 AND state = 'pending'`, l.fx.SupplierOrg); n != 0 {
		t.Fatalf("pending rows after cancel = %d", n)
	}
	if _, err := l.svc.Submit(ctx, l.actor, l.input("second-client-id-0001", "s2", "k2")); err != nil {
		t.Fatalf("replace again: %v", err)
	}
	// The hold has not ended: nothing is promoted.
	if got, err := l.jobs.PromoteDue(context.Background(), time.Now()); err != nil || containsOrg(got, l.fx.SupplierOrg) {
		t.Fatalf("promoted early: %v %v", got, err)
	}
	got, err := l.jobs.PromoteDue(context.Background(), time.Now().Add(25*time.Hour))
	if err != nil || !containsOrg(got, l.fx.SupplierOrg) {
		t.Fatalf("PromoteDue = %v, %v", got, err)
	}
	c, _ = l.svc.Status(ctx, l.fx.SupplierOrg)
	if c.CredentialsVersion != 2 || c.HasPending() || c.ClientIDHint != "0001" {
		t.Fatalf("after promote: %+v", c)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.credential_versions WHERE organization_id = $1 AND state = 'retired'`, l.fx.SupplierOrg); n != 1 {
		t.Fatalf("retired versions = %d, want 1", n)
	}
	// Signature verification retains the previous key for a full 24 hours.
	if _, err := l.jobs.PurgeCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.credential_versions WHERE organization_id=$1 AND state='retired'`, l.fx.SupplierOrg); n != 1 {
		t.Fatal("retired key purged during signal grace")
	}
	if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE supplierpay.credential_versions SET retired_at=now()-interval '25 hours' WHERE organization_id=$1 AND state='retired'`, l.fx.SupplierOrg)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// With no unpaid invoice and after the grace period, purge destroys it.
	if pr, err := l.jobs.PurgeCredentials(context.Background()); err != nil || pr.RetiredVersions < 1 {
		t.Fatalf("PurgeCredentials = %+v, %v", pr, err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.credential_versions WHERE organization_id = $1`, l.fx.SupplierOrg); n != 1 {
		t.Fatalf("versions after purge = %d, want only the current one", n)
	}

	// Toggle.
	if to, err := l.svc.Toggle(ctx, l.actor); err != nil || to != supplierpay.ConnOff {
		t.Fatalf("toggle = %v, %v", to, err)
	}

	// Disconnect destroys every version once nothing needs them.
	if _, err := l.svc.Disconnect(ctx, l.actor, supplierpay.DisconnectInput{StepUp: supplierpay.StepUp{CurrentPassword: "x"}}); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if _, err := l.jobs.PurgeCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.credential_versions WHERE organization_id = $1`, l.fx.SupplierOrg); n != 0 {
		t.Fatalf("credential versions left after disconnect+purge = %d", n)
	}
	c, _ = l.svc.Status(ctx, l.fx.SupplierOrg)
	if c.Status != supplierpay.ConnDisconnected || c.ClientIDHint != "" {
		t.Fatalf("after disconnect: %+v", c)
	}
	// Reconnect cannot bypass the payout-change hold, even after all old secrets were purged.
	if res, err := l.svc.Submit(ctx, l.actor, l.input(canaryID, canarySecret, canaryKey)); err != nil || res.Kind != supplierpay.SubmitReplaceRequested {
		t.Fatalf("reconnect = %+v, %v", res, err)
	}
	if c, _ = l.svc.Status(ctx, l.fx.SupplierOrg); c.CredentialsVersion != 2 || c.Status != supplierpay.ConnDisconnected || !c.HasPending() || *c.PendingVersion != 3 {
		t.Fatalf("after reconnect: %+v", c)
	}
	if _, err := l.jobs.PurgeCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.credential_versions WHERE organization_id = $1 AND state = 'pending'`, l.fx.SupplierOrg); n != 1 {
		t.Fatal("purge destroyed pending reconnect credentials")
	}
	if got, err := l.jobs.PromoteDue(context.Background(), time.Now()); err != nil || containsOrg(got, l.fx.SupplierOrg) {
		t.Fatalf("reconnect promoted early: %v %v", got, err)
	}
	if got, err := l.jobs.PromoteDue(context.Background(), time.Now().Add(25*time.Hour)); err != nil || !containsOrg(got, l.fx.SupplierOrg) {
		t.Fatalf("reconnect did not promote: %v %v", got, err)
	}
	if c, _ = l.svc.Status(ctx, l.fx.SupplierOrg); c.CredentialsVersion != 3 || c.Status != supplierpay.ConnActive || c.HasPending() {
		t.Fatalf("after reconnect hold: %+v", c)
	}

	// Every action left an audit row for this organization, and none holds a secret.
	rows := 0
	err = l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		r, err := tx.Query(ctx, `SELECT action, COALESCE(before::text, ''), COALESCE(after::text, '') FROM platform.audit_log
			WHERE organization_id = $1 AND action LIKE 'supplierpay.connection.%'`, l.fx.SupplierOrg)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var action, before, after string
			if err := r.Scan(&action, &before, &after); err != nil {
				return err
			}
			rows++
			for _, secret := range []string{canaryID, canarySecret, canaryKey, "second-client-id-0001", "s2", "k2", "fresh-token-value"} {
				if secret != "s2" && secret != "k2" && (strings.Contains(before, secret) || strings.Contains(after, secret)) {
					return fmt.Errorf("audit row %s leaks %q", action, secret)
				}
			}
		}
		return r.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if rows < 8 {
		t.Fatalf("audit rows = %d, want at least 8 (connect, replace x2, cancel, applied, toggle, disconnect, reconnect)", rows)
	}
}

func containsOrg(p []supplierpay.Promotion, org int64) bool {
	for _, x := range p {
		if x.OrganizationID == org {
			return true
		}
	}
	return false
}

// A suspended connection cannot take a replacement, and a promotion waits for the freeze to end.
func TestSuspendedConnectionBlocksReplaceAndPromotion(t *testing.T) {
	l := newLifecycle(t)
	ctx := l.ctx()
	if _, err := l.svc.Submit(ctx, l.actor, l.input(canaryID, canarySecret, canaryKey)); err != nil {
		t.Fatal(err)
	}
	l.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"})
	if _, err := l.svc.Submit(ctx, l.actor, l.input("second-client-id-0001", "s2", "k2")); err != nil {
		t.Fatal(err)
	}
	freeze := func(on bool) {
		err := l.db.InTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
			if on {
				_, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET admin_suspended_at = now(), admin_suspension_reason = '{"ar":"x","en":"y"}' WHERE organization_id = $1`, l.fx.SupplierOrg)
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET admin_suspended_at = NULL, admin_suspension_reason = NULL WHERE organization_id = $1`, l.fx.SupplierOrg)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	freeze(true)
	got, err := l.jobs.PromoteDue(context.Background(), time.Now().Add(48*time.Hour))
	if err != nil || containsOrg(got, l.fx.SupplierOrg) {
		t.Fatalf("a frozen connection was promoted: %v %v", got, err)
	}
	c, _ := l.svc.Status(ctx, l.fx.SupplierOrg)
	if !c.Suspended() || c.SuspensionReason["en"] != "y" {
		t.Fatalf("suspension not visible to the supplier: %+v", c)
	}
	freeze(false)
	if got, _ := l.jobs.PromoteDue(context.Background(), time.Now().Add(48*time.Hour)); !containsOrg(got, l.fx.SupplierOrg) {
		t.Fatal("the promotion did not run after the freeze ended")
	}
}

// Disconnect is refused while an unpaid invoice is open and, with CancelUnpaid,
// flags it for cancellation but keeps the credentials the cancel job will need.
func TestDisconnectWithOpenInvoices(t *testing.T) {
	l := newLifecycle(t)
	ctx := l.ctx()
	if _, err := l.svc.Submit(ctx, l.actor, l.input(canaryID, canarySecret, canaryKey)); err != nil {
		t.Fatal(err)
	}
	c, _ := l.svc.Status(ctx, l.fx.SupplierOrg)
	err := l.db.InTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO supplierpay.invoices
			(supplier_org_id, buyer_org_id, buyer_branch_id, order_id, shipment_id, connection_id, credentials_version,
			 supplier_reference, amount, status, return_token_hash)
			VALUES ($1, $2, $3, $4, $5, $6, 1, $7, 125.10, 'awaiting_payment', decode(repeat('cd', 32), 'hex'))`,
			l.fx.SupplierOrg, l.fx.BuyerOrg, l.fx.BuyerBranch, l.fx.OrderID, l.fx.ShipmentID, c.ID,
			fmt.Sprintf("D24-%s-ABCDEFGH", l.fx.ShipmentNumber))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	in := supplierpay.DisconnectInput{StepUp: supplierpay.StepUp{CurrentPassword: "x"}}
	if _, err := l.svc.Disconnect(ctx, l.actor, in); !errors.Is(err, supplierpay.ErrOpenInvoices) {
		t.Fatalf("disconnect with an open invoice: %v", err)
	}
	if c, _ := l.svc.Status(ctx, l.fx.SupplierOrg); c.Status != supplierpay.ConnActive || c.OpenInvoices != 1 {
		t.Fatalf("status = %+v", c)
	}
	in.CancelUnpaid = true
	res, err := l.svc.Disconnect(ctx, l.actor, in)
	if err != nil || res.CancelRequested != 1 {
		t.Fatalf("disconnect with cancel = %+v, %v", res, err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE connection_id = $1 AND cancel_requested_at IS NOT NULL`, c.ID); n != 1 {
		t.Fatalf("invoices flagged = %d", n)
	}
	// The unpaid invoice still needs the credentials, so the purge keeps them.
	if _, err := l.jobs.PurgeCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.credential_versions WHERE organization_id = $1`, l.fx.SupplierOrg); n != 1 {
		t.Fatalf("credentials purged while an invoice still needs them: %d", n)
	}
}

// The attempt counter and the step-up lockout read the platform audit log.
func TestAuditCountsAgainstPostgres(t *testing.T) {
	l := newLifecycle(t)
	ctx := l.ctx()
	since := time.Now().Add(-time.Minute)
	if n, err := l.repo.CountAudit(ctx, supplierpay.AuditCount{ActorUserID: l.fx.SupplierUser, Actions: []string{supplierpay.AuditStepUpFailed}, Since: since}); err != nil || n != 0 {
		t.Fatalf("before: %d, %v", n, err)
	}
	for i := 0; i < 3; i++ {
		if err := l.repo.RecordAudit(ctx, supplierpay.Audit{
			OrganizationID: l.fx.SupplierOrg, ActorUserID: l.fx.SupplierUser, Action: supplierpay.AuditStepUpFailed,
			EntityType: "supplierpay_connection", EntityID: fmt.Sprint(l.fx.SupplierOrg), After: map[string]any{"outcome": "failed"},
		}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := l.repo.CountAudit(ctx, supplierpay.AuditCount{ActorUserID: l.fx.SupplierUser, Actions: []string{supplierpay.AuditStepUpFailed}, Since: since})
	if err != nil || n != 3 {
		t.Fatalf("after: %d, %v", n, err)
	}
}
