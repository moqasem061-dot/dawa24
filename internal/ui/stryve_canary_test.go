package ui

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/notifications"
	notificationspg "github.com/moqasem061-dot/dawa24/internal/modules/notifications/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/mailer"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
)

// The secret leak test (SC-004, quickstart). It connects with known canary
// credentials, drives every supplier page and action, and asserts the canaries
// appear nowhere: not in a page or redirect, an audit row, a notification, an
// e-mail, a log line, a stored credential column, or an error.
//
// Later stories extend leakSurface with the checkout, pay, go, order, admin and
// ERP surfaces (tasks T062 and T092). It needs a PostgreSQL role without
// BYPASSRLS (TEST_DATABASE_URL) and is skipped otherwise.

const (
	canaryClientID = "canary-client-id-9f3a1c"
	canarySecret   = "canary-client-secret-77c1d2"
	canaryKey      = "canary-secret-key-b5d2e3"
	canaryPassword = "Canary-Password-1!"
)

// leakSurface collects every text the feature produced, for scanning.
type leakSurface struct {
	mu        sync.Mutex
	parts     []string
	forbidden []string
}

func (l *leakSurface) add(label, text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.parts = append(l.parts, label+": "+text)
}

func (l *leakSurface) addResponse(label string, w *httptest.ResponseRecorder) {
	var headers strings.Builder
	for k, v := range w.Header() {
		headers.WriteString(k + "=" + strings.Join(v, ",") + "\n")
	}
	l.add(label, headers.String()+w.Body.String())
}

// assertNoCanary fails for every canary found anywhere on the surface.
func (l *leakSurface) assertNoCanary(t *testing.T, canaries ...string) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	canaries = append(canaries, l.forbidden...)
	for _, part := range l.parts {
		for _, c := range canaries {
			if strings.Contains(part, c) {
				snippet := part
				if len(snippet) > 300 {
					snippet = snippet[:300]
				}
				t.Errorf("canary %q found in %s...", c, snippet)
			}
		}
	}
}

// recordingMail captures every e-mail the feature sends.
type recordingMail struct {
	mailer.Mailer
	surface *leakSurface
	sent    int
}

func (m *recordingMail) SendNotification(_ context.Context, to, title, body, actionURL, lang string) error {
	m.sent++
	m.surface.add("email to "+to, title+"\n"+body+"\n"+actionURL)
	return nil
}

type fixedPeople []supplierpay.Person

func (p fixedPeople) MembersWith(context.Context, int64, string) ([]supplierpay.Person, error) {
	return p, nil
}

type canaryStepUp struct{}

func (canaryStepUp) MFAEnabled(context.Context, int64) (bool, error) { return false, nil }
func (canaryStepUp) VerifyPassword(_ context.Context, _ int64, pw string) error {
	if pw != canaryPassword {
		return supplierpay.ErrWrongPassword
	}
	return nil
}
func (canaryStepUp) VerifyMFA(context.Context, int64, string) (bool, error) { return true, nil }

func TestStryveSettingsLeakNoSecret(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" || testing.Short() {
		t.Skip("TEST_DATABASE_URL not set; the leak test needs PostgreSQL")
	}
	ctx0, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := database.Open(ctx0, config.Database{URL: dsn, MaxConns: 6, MinConns: 1, MaxConnLifetime: time.Hour, MaxConnIdleTime: time.Minute, StatementTimeout: 20 * time.Second})
	if err != nil {
		t.Skipf("cannot connect to the database: %v", err)
	}
	defer db.Close()
	var bypass bool
	if err := db.Pool().QueryRow(ctx0, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&bypass); err == nil && bypass {
		t.Skip("the role bypasses row-level security; use the application role")
	}
	var present bool
	if err := db.Pool().QueryRow(ctx0, `SELECT to_regclass('supplierpay.connections') IS NOT NULL`).Scan(&present); err != nil || !present {
		t.Fatalf("supplierpay schema missing (err=%v)", err)
	}

	// --- fixture: one supplier organization and a user -----------------------
	base := time.Now().UnixNano()/1000 + 500
	org, user := base, base
	sys := database.AsSystem(context.Background())
	if err := db.InTx(sys, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO org.organizations (id, name) VALUES ($1, '{"en":"Canary supplier"}')`, org); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO identity.users (id, email, password_hash) VALUES ($1, $2, 'x')`, user, fmt.Sprintf("canary-%d@example.test", base))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.InTx(sys, func(ctx context.Context, tx pgx.Tx) error {
			_, _ = tx.Exec(ctx, `DELETE FROM supplierpay.connections WHERE organization_id = $1`, org)
			_, _ = tx.Exec(ctx, `DELETE FROM identity.users WHERE id = $1`, user)
			_, err := tx.Exec(ctx, `DELETE FROM org.organizations WHERE id = $1`, org)
			return err
		})
	})

	// --- the real stack over a fake Stryve ---------------------------------
	surface := &leakSurface{}
	srv := fake.New(
		fake.Account{ClientID: canaryClientID, ClientSecret: canarySecret, SigningKey: canaryKey},
		fake.Account{ClientID: canaryClientID + "-2", ClientSecret: canarySecret + "-2", SigningKey: canaryKey + "-2"},
	)
	defer srv.Close()
	logs := &bytes.Buffer{}
	log := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	client, err := stryve.New(stryve.Config{BaseURL: srv.URL, Log: log, Timeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	box, _ := secretbox.New(map[string][]byte{"v1": key}, "v1")
	mail := &recordingMail{surface: surface}
	notifSvc := notifications.NewService(notificationspg.NewRepository(db), log)
	svc := supplierpay.NewConnectionService(supplierpay.ConnectionDeps{
		Repo: supplierpaypg.NewRepository(db), Jobs: supplierpaypg.NewJobsRepository(db), Box: box, Client: client,
		StepUp:   canaryStepUp{},
		Notifier: supplierpayports.Notifier{Notifications: notifSvc, Mail: mail, Log: log},
		Dir:      fixedPeople{{UserID: user, Email: "owner@example.test"}},
		Log:      log,
	})
	h, _ := stryveHandler(t, true)
	h.supplierPay = nil
	h.SetSupplierPay(svc)
	h.log = log
	actor := authctx.Actor{UserID: user, OrganizationID: org, OrgID: org, OrgType: "vendor", OrgStatus: "approved", Permissions: []string{"vendor.payment_integration.manage"}}
	router := stryveRouter(h, &actor, false)

	do := func(label string, req *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		surface.addResponse(label, w)
		return w
	}
	post := func(path string, v url.Values) *httptest.ResponseRecorder {
		return do("POST "+path, stryvePost(path, v))
	}
	page := func() {
		for _, lang := range []string{"ar", "en"} {
			do("GET page "+lang, httptest.NewRequest(http.MethodGet, stryvePaths[0].path+"?lang="+lang, nil))
		}
	}
	form := func(id, secret, signing, password string) url.Values {
		return url.Values{"client_id": {id}, "client_secret": {secret}, "signing_key": {signing}, "current_password": {password}}
	}

	// A wrong password, the real connect, a replace, a cancel, toggles, a
	// disconnect, each followed by the page in both languages.
	post(stryvePaths[1].path, form(canaryClientID, canarySecret, canaryKey, canaryPassword+"-wrong"))
	page()
	if w := post(stryvePaths[1].path, form(canaryClientID, canarySecret, canaryKey, canaryPassword)); w.Code != http.StatusSeeOther {
		t.Fatalf("connect = %d", w.Code)
	}
	page()
	canaryBuyerSurfaces(t, canaryBuyerFixture{db: db, supplier: org, user: user, connections: svc, box: box, client: client, server: srv, surface: surface, handler: h})
	post(stryvePaths[1].path, form(canaryClientID+"-2", canarySecret+"-2", canaryKey+"-2", canaryPassword)) // replace
	page()
	post(stryvePaths[1].path, form(canaryClientID, canarySecret+"-bad", canaryKey, canaryPassword)) // pending exists
	post(stryvePaths[2].path, url.Values{})                                                         // cancel pending
	post(stryvePaths[3].path, url.Values{})                                                         // toggle off
	post(stryvePaths[3].path, url.Values{})                                                         // toggle on
	page()
	post(stryvePaths[4].path, form("", "", "", canaryPassword)) // disconnect without the confirmation box
	d := form("", "", "", canaryPassword)
	d.Set("confirm", "1")
	post(stryvePaths[4].path, d)
	page()
	if _, err := svc.PurgeCredentials(context.Background()); err != nil {
		t.Fatal(err)
	}
	// A failing Stryve is logged by our code only.
	srv.SetMode(fake.Mode500)
	post(stryvePaths[1].path, form(canaryClientID, canarySecret, canaryKey, canaryPassword))
	srv.SetMode(fake.ModeOK)

	// --- everything else the feature wrote -----------------------------------
	surface.add("slog", logs.String())
	_ = db.InReadTx(database.WithTenant(context.Background(), org), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT action, COALESCE(before::text,''), COALESCE(after::text,'') FROM platform.audit_log WHERE organization_id = $1`, org)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var a, b, c string
			_ = rows.Scan(&a, &b, &c)
			surface.add("audit "+a, b+" "+c)
			n++
		}
		if n < 6 {
			t.Errorf("only %d audit rows were written", n)
		}
		return rows.Err()
	})
	_ = db.InReadTx(sys, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT title, body FROM notifications.logs WHERE user_id = $1`, user)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var a, b string
			_ = rows.Scan(&a, &b)
			surface.add("notification", a+" "+b)
			n++
		}
		if n == 0 {
			t.Error("no in-app notification was written")
		}
		return rows.Err()
	})
	if mail.sent == 0 {
		t.Error("no alert e-mail was sent")
	}
	// The credential columns hold ciphertext only (the connection was destroyed
	// by the disconnect and purge, so read what the last connect left, if any).
	_ = db.InReadTx(sys, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT encode(client_id_enc,'escape') || encode(client_secret_enc,'escape') || encode(signing_key_enc,'escape') || client_id_hint FROM supplierpay.credential_versions WHERE organization_id = $1`, org)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			surface.add("credential columns", s)
		}
		return rows.Err()
	})
	_ = notifications.EventSupplierPayConnectionChanged

	surface.assertNoCanary(t, canaryClientID, canarySecret, canaryKey, canaryPassword)
}
