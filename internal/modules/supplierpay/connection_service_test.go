package supplierpay

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
)

func ctx() context.Context { return context.Background() }

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("err = %v, want %v", got, want)
	}
}

func (e *env) connected(t *testing.T) {
	t.Helper()
	if _, err := e.svc.Submit(ctx(), e.actor, e.good()); err != nil {
		t.Fatalf("connect: %v", err)
	}
}

func (e *env) stryveCalls() int { return len(e.srv.Requests()) }

// --- step-up ---------------------------------------------------------------

func TestSubmitRequiresTheCurrentPassword(t *testing.T) {
	e := newEnv(t, nil)
	in := e.good()
	in.StepUp.CurrentPassword = "wrong"
	_, err := e.svc.Submit(ctx(), e.actor, in)
	wantErr(t, err, ErrStepUpPassword)
	if e.stryveCalls() != 0 {
		t.Error("Stryve was contacted before the user confirmed their identity")
	}
	if c, _ := e.svc.Status(ctx(), testOrg); c != nil {
		t.Error("a connection was saved after a failed step-up")
	}
	if n, _ := e.repo.CountAudit(ctx(), AuditCount{Actions: []string{AuditStepUpFailed}, Since: e.clock.Now().Add(-time.Hour)}); n != 1 {
		t.Errorf("failed step-up audit rows = %d, want 1", n)
	}
}

func TestSubmitRequiresTOTPWhenMFAIsOn(t *testing.T) {
	e := newEnv(t, nil)
	e.stepUp.mfa = true
	in := e.good()
	_, err := e.svc.Submit(ctx(), e.actor, in)
	wantErr(t, err, ErrStepUpCode)
	in.StepUp.TOTPCode = "000000"
	_, err = e.svc.Submit(ctx(), e.actor, in)
	wantErr(t, err, ErrStepUpCode)
	if e.stryveCalls() != 0 {
		t.Error("Stryve was contacted without a valid second factor")
	}
	in.StepUp.TOTPCode = "123456"
	if _, err := e.svc.Submit(ctx(), e.actor, in); err != nil {
		t.Fatalf("with the right code: %v", err)
	}
}

func TestStepUpLocksAfterFiveFailuresInFifteenMinutes(t *testing.T) {
	e := newEnv(t, nil)
	bad := e.good()
	bad.StepUp.CurrentPassword = "wrong"
	for i := 0; i < 5; i++ {
		_, err := e.svc.Submit(ctx(), e.actor, bad)
		wantErr(t, err, ErrStepUpPassword)
		e.clock.advance(time.Minute)
	}
	before := e.stepUp.calls
	_, err := e.svc.Submit(ctx(), e.actor, e.good()) // the right password, but locked
	wantErr(t, err, ErrStepUpLocked)
	if e.stepUp.calls != before {
		t.Error("the password was checked while the form was locked")
	}
	// The window slides: once the oldest failures are 15 minutes old the lock ends.
	e.clock.advance(11 * time.Minute)
	if _, err := e.svc.Submit(ctx(), e.actor, e.good()); err != nil {
		t.Fatalf("after the lock expired: %v", err)
	}
}

func TestAnAccountLockoutIsReportedAsLocked(t *testing.T) {
	e := newEnv(t, nil)
	e.stepUp.locked = true
	_, err := e.svc.Submit(ctx(), e.actor, e.good())
	wantErr(t, err, ErrStepUpLocked)
}

func TestSubmitLimitsAttemptsPerOrganization(t *testing.T) {
	e := newEnv(t, nil)
	e.srv.SetPathMode("/oauth2/token", fake.ModeInvalidSignature) // every probe fails
	for i := 0; i < 5; i++ {
		if _, err := e.svc.Submit(ctx(), e.actor, e.good()); err == nil {
			t.Fatal("expected the probe to fail")
		}
	}
	calls := e.stryveCalls()
	_, err := e.svc.Submit(ctx(), e.actor, e.good())
	wantErr(t, err, ErrAttemptsLimited)
	if e.stryveCalls() != calls {
		t.Error("a limited attempt still reached Stryve")
	}
	e.clock.advance(11 * time.Minute)
	e.srv.SetPathMode("/oauth2/token", fake.ModeOK)
	if _, err := e.svc.Submit(ctx(), e.actor, e.good()); err != nil {
		t.Fatalf("after the window: %v", err)
	}
}

func TestSubmitValidatesFields(t *testing.T) {
	e := newEnv(t, nil)
	in := e.good()
	in.Credentials.SigningKey = "   "
	_, err := e.svc.Submit(ctx(), e.actor, in)
	wantErr(t, err, ErrFieldRequired)
	in = e.good()
	in.Credentials.ClientSecret = strings.Repeat("x", 257)
	_, err = e.svc.Submit(ctx(), e.actor, in)
	wantErr(t, err, ErrFieldTooLong)
	if e.stryveCalls() != 0 {
		t.Error("invalid input reached Stryve")
	}
}

// --- the probe, fail closed (research R3) ----------------------------------

func TestProbeFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(*env)
		want  error
	}{
		{"wrong client secret", func(e *env) {
			e.srv.AddAccount(fake.Account{ClientID: canaryID, ClientSecret: "other", SigningKey: canaryKey})
		}, ErrProbeCredentialsRejected},
		{"wrong signing key", func(e *env) {
			e.srv.AddAccount(fake.Account{ClientID: canaryID, ClientSecret: canarySecret, SigningKey: "other-key"})
		}, ErrProbeSignatureRejected},
		{"success true for an impossible reference", func(e *env) { e.srv.SetPathMode("/payments/invoices/check-status", fake.ModeSuccessTrueEverything) }, ErrProbeUnexpected},
		{"server error on the status call", func(e *env) { e.srv.SetPathMode("/payments/invoices/check-status", fake.Mode500) }, ErrProbeUnavailable},
		{"server error on the token call", func(e *env) { e.srv.SetPathMode("/oauth2/token", fake.Mode500) }, ErrProbeUnavailable},
		{"html answer", func(e *env) { e.srv.SetPathMode("/payments/invoices/check-status", fake.ModeHTML) }, ErrProbeUnavailable},
		{"timeout", func(e *env) {
			e.srv.SlowFor = 3 * time.Second
			e.srv.SetPathMode("/payments/invoices/check-status", fake.ModeSlow)
		}, ErrProbeUnavailable},
		{"rate limited", func(e *env) { e.srv.SetPathMode("/payments/invoices/check-status", fake.Mode429) }, ErrProbeUnavailable},
		{"redirect", func(e *env) { e.srv.SetPathMode("/payments/invoices/check-status", fake.ModeRedirect) }, ErrProbeUnexpected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, nil)
			tc.setup(e)
			_, err := e.svc.Submit(ctx(), e.actor, e.good())
			wantErr(t, err, tc.want)
			if c, _ := e.svc.Status(ctx(), testOrg); c != nil {
				t.Error("credentials were saved although the probe failed")
			}
			if n, _ := e.repo.CountAudit(ctx(), AuditCount{OrganizationID: testOrg, Actions: []string{AuditAttemptFailed}, Since: e.clock.Now().Add(-time.Hour)}); n != 1 {
				t.Errorf("failed attempt audit rows = %d, want 1", n)
			}
			if len(e.notif.notices) != 0 {
				t.Error("managers were alerted about a connection that was never made")
			}
		})
	}
}

func TestProbePassesOnANotFoundAnswer(t *testing.T) {
	for name, status := range map[string]int{"404": 404, "422": 422, "400": 400} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, nil)
			e.srv.NotFoundStatus = status
			if _, err := e.svc.Submit(ctx(), e.actor, e.good()); err != nil {
				t.Fatalf("probe: %v", err)
			}
		})
	}
	// success:false with HTTP 200 is also "not found".
	e := newEnv(t, nil)
	e.srv.NotFoundStatus = 200
	if _, err := e.svc.Submit(ctx(), e.actor, e.good()); err != nil {
		t.Fatalf("probe with a 200 success:false: %v", err)
	}
}

func TestProbeDoesNotSignAnAmountOrCreateAnInvoice(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	for _, r := range e.srv.Requests() {
		if r.Path == "/payments/invoices/create" || r.Path == "/payments/invoices/cancel" {
			t.Fatalf("the probe called %s", r.Path)
		}
	}
	probes := e.srv.RequestsTo("/payments/invoices/check-status")
	if len(probes) != 1 || !strings.HasPrefix(probes[0].Fields["supplier_reference"], "D24-PROBE-") {
		t.Fatalf("probe requests = %+v", probes)
	}
}

// --- connect, replace, cancel, promote --------------------------------------

func TestFirstConnectIsActiveNowAndStoredEncrypted(t *testing.T) {
	e := newEnv(t, nil)
	res, err := e.svc.Submit(ctx(), e.actor, e.good())
	if err != nil || res.Kind != SubmitConnected {
		t.Fatalf("Submit = %+v, %v", res, err)
	}
	c, _ := e.svc.Status(ctx(), testOrg)
	if c == nil || c.Status != ConnActive || c.CredentialsVersion != 1 || c.ClientIDHint != "9f3a" || c.HasPending() {
		t.Fatalf("connection = %+v", c)
	}
	sealed, _ := e.repo.LoadCredentials(ctx(), testOrg, 1)
	for _, blob := range [][]byte{sealed.ClientIDEnc, sealed.ClientSecretEnc, sealed.SigningKeyEnc, sealed.TokenEnc} {
		if len(blob) == 0 {
			t.Fatal("a credential field was stored empty")
		}
		for _, canary := range []string{canaryID, canarySecret, canaryKey} {
			if strings.Contains(string(blob), canary) {
				t.Fatal("a credential is stored in plaintext")
			}
		}
	}
	// It opens only with the right row and column (AAD).
	cred, err := e.svc.Vault().Open(ctx(), c.ID, testOrg, 1)
	if err != nil || cred.ClientSecret != canarySecret || cred.SigningKey != canaryKey || cred.AccessToken == "" {
		t.Fatalf("Open = %v", err)
	}
	if _, err := e.box.Decrypt(sealed.KeyID, sealed.ClientSecretEnc, CredentialAAD(testOrg, ColSigningKey, 1)); err == nil {
		t.Error("the secret decrypts under the signing key's AAD")
	}
	if _, err := e.box.Decrypt(sealed.KeyID, sealed.ClientSecretEnc, CredentialAAD(testOrg+1, ColClientSecret, 1)); err == nil {
		t.Error("the secret decrypts under another organization's AAD")
	}
}

func TestConnectedAgainIsAReplaceNotAConnect(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	e.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "second-secret", SigningKey: "second-key"})
	in := e.good()
	in.Credentials = PlainCredentials{ClientID: "second-client-id-0001", ClientSecret: "second-secret", SigningKey: "second-key"}
	res, err := e.svc.Submit(ctx(), e.actor, in)
	if err != nil || res.Kind != SubmitReplaceRequested || res.EffectiveAt == nil {
		t.Fatalf("Submit = %+v, %v", res, err)
	}
	if want := e.clock.Now().Add(24 * time.Hour); !res.EffectiveAt.Equal(want) {
		t.Errorf("effective at %v, want %v", res.EffectiveAt, want)
	}
	c, _ := e.svc.Status(ctx(), testOrg)
	if c.CredentialsVersion != 1 || !c.HasPending() || *c.PendingVersion != 2 || c.PendingHint != "0001" || c.ClientIDHint != "9f3a" {
		t.Fatalf("connection = %+v", c)
	}
	// While the hold runs, new invoices still use the old credentials.
	cred, err := e.svc.Vault().Open(ctx(), c.ID, testOrg, c.CredentialsVersion)
	if err != nil || cred.ClientID != canaryID {
		t.Fatalf("current credentials changed during the hold: %v", err)
	}
	// A second replacement is refused while one waits.
	_, err = e.svc.Submit(ctx(), e.actor, in)
	wantErr(t, err, ErrPendingExists)
}

func TestPendingReplacementCanBeCancelled(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	e.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"})
	in := e.good()
	in.Credentials = PlainCredentials{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"}
	if _, err := e.svc.Submit(ctx(), e.actor, in); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.CancelPending(ctx(), e.actor); err != nil {
		t.Fatalf("CancelPending: %v", err)
	}
	c, _ := e.svc.Status(ctx(), testOrg)
	if c.HasPending() {
		t.Fatal("the pending replacement survived its cancellation")
	}
	wantErr(t, e.svc.CancelPending(ctx(), e.actor), ErrNoPending)
	// Nothing to promote any more.
	e.clock.advance(25 * time.Hour)
	if n, _ := e.svc.PromoteDue(ctx()); n != 0 {
		t.Errorf("promoted %d cancelled replacements", n)
	}
}

func TestPromoteAppliesAReplacementOnlyAfterTheHold(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	e.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"})
	in := e.good()
	in.Credentials = PlainCredentials{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"}
	if _, err := e.svc.Submit(ctx(), e.actor, in); err != nil {
		t.Fatal(err)
	}
	e.notif.notices = nil

	e.clock.advance(23*time.Hour + 59*time.Minute)
	if n, err := e.svc.PromoteDue(ctx()); err != nil || n != 0 {
		t.Fatalf("promoted %d before the hold ended (%v)", n, err)
	}
	e.clock.advance(2 * time.Minute)
	if n, err := e.svc.PromoteDue(ctx()); err != nil || n != 1 {
		t.Fatalf("promoted %d after the hold (%v), want 1", n, err)
	}
	c, _ := e.svc.Status(ctx(), testOrg)
	if c.CredentialsVersion != 2 || c.HasPending() || c.ClientIDHint != "0001" {
		t.Fatalf("connection after promotion = %+v", c)
	}
	if len(e.notif.notices) != 3 {
		t.Errorf("promotion alerts = %d, want one per manager (3)", len(e.notif.notices))
	}
	if n, _ := e.svc.PromoteDue(ctx()); n != 0 {
		t.Error("a promotion ran twice")
	}
}

func TestPromoteSkipsASuspendedConnection(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	e.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"})
	in := e.good()
	in.Credentials = PlainCredentials{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"}
	_, _ = e.svc.Submit(ctx(), e.actor, in)
	now := e.clock.Now()
	e.repo.conns[testOrg].AdminSuspendedAt = &now // an admin froze it while investigating
	e.clock.advance(25 * time.Hour)
	if n, _ := e.svc.PromoteDue(ctx()); n != 0 {
		t.Fatal("a frozen connection was promoted")
	}
	if e.repo.currentVersion(testOrg) != 1 {
		t.Fatal("the destination changed while frozen")
	}
	// A frozen connection cannot stage a new replacement either.
	e.repo.conns[testOrg].PendingVersion = nil
	_, err := e.svc.Submit(ctx(), e.actor, in)
	wantErr(t, err, ErrSuspended)
}

// --- toggle and disconnect --------------------------------------------------

func TestToggleSwitchesBetweenActiveAndOff(t *testing.T) {
	e := newEnv(t, nil)
	if _, err := e.svc.Toggle(ctx(), e.actor); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("toggle before connecting: %v", err)
	}
	e.connected(t)
	to, err := e.svc.Toggle(ctx(), e.actor)
	if err != nil || to != ConnOff {
		t.Fatalf("Toggle = %v, %v", to, err)
	}
	if c, _ := e.svc.Status(ctx(), testOrg); c.UsableForNewInvoices() {
		t.Error("an off connection is usable for new invoices")
	}
	if to, _ = e.svc.Toggle(ctx(), e.actor); to != ConnActive {
		t.Fatalf("second toggle = %v", to)
	}
}

func TestDisconnectNeedsStepUpAndIsRefusedWithOpenInvoices(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	_, err := e.svc.Disconnect(ctx(), e.actor, DisconnectInput{StepUp: StepUp{CurrentPassword: "nope"}})
	wantErr(t, err, ErrStepUpPassword)

	e.repo.unpaid[testOrg] = 2
	ok := DisconnectInput{StepUp: StepUp{CurrentPassword: "CorrectHorse1!"}}
	_, err = e.svc.Disconnect(ctx(), e.actor, ok)
	wantErr(t, err, ErrOpenInvoices)
	if c, _ := e.svc.Status(ctx(), testOrg); c.Status != ConnActive {
		t.Fatal("the connection was disconnected despite open invoices")
	}

	ok.CancelUnpaid = true
	res, err := e.svc.Disconnect(ctx(), e.actor, ok)
	if err != nil || res.CancelRequested != 2 {
		t.Fatalf("Disconnect = %+v, %v", res, err)
	}
	if c, _ := e.svc.Status(ctx(), testOrg); c.Status != ConnDisconnected || c.UsableForNewInvoices() {
		t.Fatalf("connection after disconnect = %+v", c)
	}
	_, err = e.svc.Disconnect(ctx(), e.actor, ok)
	wantErr(t, err, ErrNotConnected)
}

func TestReconnectAfterDisconnectWaitsForHold(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	if _, err := e.svc.Disconnect(ctx(), e.actor, DisconnectInput{StepUp: StepUp{CurrentPassword: "CorrectHorse1!"}}); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.Submit(ctx(), e.actor, e.good())
	if err != nil || res.Kind != SubmitReplaceRequested || res.EffectiveAt == nil || !res.EffectiveAt.Equal(e.clock.Now().Add(PendingHold)) {
		t.Fatalf("reconnect = %+v, %v", res, err)
	}
	c, _ := e.svc.Status(ctx(), testOrg)
	if c.Status != ConnDisconnected || c.CredentialsVersion != 1 || !c.HasPending() || *c.PendingVersion != 2 || c.UsableForNewInvoices() {
		t.Fatalf("connection = %+v", c)
	}
	_, err = e.svc.Submit(ctx(), e.actor, e.good())
	wantErr(t, err, ErrPendingExists)
}

// --- alerts and audit -------------------------------------------------------

func TestEveryChangeAlertsAllManagersInAppAndByEmail(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	want := map[int64]string{1: "owner@example.test", 2: "manager@example.test", testUser: "me@example.test"}
	if len(e.notif.notices) != 3 {
		t.Fatalf("notices = %d, want 3", len(e.notif.notices))
	}
	for _, n := range e.notif.notices {
		if n.Event != EventConnectionChanged || n.OrganizationID != testOrg || want[n.UserID] != n.Email {
			t.Errorf("notice = %+v", n)
		}
		if n.Vars["change_ar"] == "" || n.Vars["change_en"] == "" {
			t.Errorf("an alert needs both languages: %+v", n.Vars)
		}
	}
	e.notif.notices = nil
	e.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"})
	in := e.good()
	in.Credentials = PlainCredentials{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"}
	_, _ = e.svc.Submit(ctx(), e.actor, in)
	if len(e.notif.notices) != 3 || !strings.Contains(e.notif.notices[0].Vars["detail_en"], "2026-11-30 12:00") {
		t.Fatalf("replace alerts = %+v", e.notif.notices)
	}
	e.notif.notices = nil
	_ = e.svc.CancelPending(ctx(), e.actor)
	_, _ = e.svc.Toggle(ctx(), e.actor)
	_, _ = e.svc.Disconnect(ctx(), e.actor, DisconnectInput{StepUp: StepUp{CurrentPassword: "CorrectHorse1!"}})
	if len(e.notif.notices) != 9 {
		t.Fatalf("alerts for cancel, toggle and disconnect = %d, want 9", len(e.notif.notices))
	}
}

func TestEveryActionWritesOneAuditRowWithoutSecrets(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	e.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "s2-secret-value", SigningKey: "k2-signing-value"})
	in := e.good()
	in.Credentials = PlainCredentials{ClientID: "second-client-id-0001", ClientSecret: "s2-secret-value", SigningKey: "k2-signing-value"}
	in.StepUp.CurrentPassword = "bad"
	_, _ = e.svc.Submit(ctx(), e.actor, in) // failed step-up
	in.StepUp.CurrentPassword = "CorrectHorse1!"
	_, _ = e.svc.Submit(ctx(), e.actor, in) // replace requested
	_ = e.svc.CancelPending(ctx(), e.actor)
	_, _ = e.svc.Toggle(ctx(), e.actor)
	e.clock.advance(30 * time.Hour)
	_, _ = e.svc.Disconnect(ctx(), e.actor, DisconnectInput{StepUp: StepUp{CurrentPassword: "CorrectHorse1!"}})
	e.srv.SetPathMode("/oauth2/token", fake.Mode500)
	_, _ = e.svc.Submit(ctx(), e.actor, e.good()) // failed probe

	got := map[string]int{}
	for _, a := range e.repo.audits {
		got[a.Action]++
		if a.OrganizationID != testOrg || a.EntityType == "" || a.EntityID == "" || a.After["outcome"] == nil && a.Action != AuditPendingApplied {
			t.Errorf("incomplete audit row: %+v", a)
		}
		if a.ActorUserID != testUser {
			t.Errorf("audit row without the actor: %+v", a)
		}
		dump := fmt.Sprintf("%+v", a)
		for _, secret := range []string{canaryID, canarySecret, canaryKey, "s2-secret-value", "k2-signing-value", "CorrectHorse1!", "second-client-id-0001"} {
			if strings.Contains(dump, secret) {
				t.Errorf("audit row leaks %q: %s", secret, dump)
			}
		}
	}
	for action, want := range map[string]int{
		AuditConnect: 1, AuditStepUpFailed: 1, AuditReplaceRequested: 1, AuditPendingCancelled: 1,
		AuditToggled: 1, AuditDisconnected: 1, AuditAttemptFailed: 1,
	} {
		if got[action] != want {
			t.Errorf("audit rows for %s = %d, want %d (all: %v)", action, got[action], want, got)
		}
	}
}

func TestNoSecretReachesLogsOrNotices(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	_, _ = e.svc.Submit(ctx(), e.actor, SubmitInput{
		Credentials: PlainCredentials{ClientID: canaryID, ClientSecret: canarySecret + "-bad", SigningKey: canaryKey},
		StepUp:      StepUp{CurrentPassword: "CorrectHorse1!"},
	})
	out := e.logs.String() + fmt.Sprintf("%+v", e.notif.notices)
	for _, secret := range []string{canaryID, canarySecret, canaryKey} {
		if strings.Contains(out, secret) {
			t.Errorf("output leaks %q", secret)
		}
	}
}

func TestPromoteLeavesAnAuditRowFromTheSystem(t *testing.T) {
	e := newEnv(t, nil)
	e.connected(t)
	e.srv.AddAccount(fake.Account{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"})
	in := e.good()
	in.Credentials = PlainCredentials{ClientID: "second-client-id-0001", ClientSecret: "s2", SigningKey: "k2"}
	_, _ = e.svc.Submit(ctx(), e.actor, in)
	e.clock.advance(25 * time.Hour)
	_, _ = e.svc.PromoteDue(ctx())
	found := false
	for _, a := range e.repo.audits {
		found = found || a.Action == AuditPendingApplied
	}
	if !found {
		t.Fatal("applying a pending replacement left no audit row")
	}
}

var _ = stryve.CodeUnavailable
