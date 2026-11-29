package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	commercepg "github.com/moqasem061-dot/dawa24/internal/modules/commerce/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx/authctxtest"
	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/features"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryvegate"
	"github.com/moqasem061-dot/dawa24/internal/ui"
)

func TestStryveWebsiteAndERPConcurrentAcceptance(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	t.Setenv("APP_ENV", "dev")
	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("REDIS_URL", "redis://127.0.0.1:16379/0")
	t.Setenv("STRYVE_ENABLED", "true")
	t.Setenv("STRYVE_BASE_URL", "https://stryve.example.test")
	t.Setenv("SECRETS_ENCRYPTION_KEYS_FILE", "")
	t.Setenv("SECRETS_ENCRYPTION_KEYS", "test:"+base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("SECRETS_ACTIVE_KEY_ID", "test")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := database.Open(context.Background(), config.Database{URL: dsn, MaxConns: 5, MinConns: 1, StatementTimeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	restore := features.SetGlobal(features.NewStatic(map[string]bool{features.KeyStryveEnabled: true}))
	t.Cleanup(restore)
	wasDeployed := stryvegate.DeploymentEnabled()
	stryvegate.SetDeployment(true)
	t.Cleanup(func() { stryvegate.SetDeployment(wasDeployed) })
	base := time.Now().UnixNano() / 1000
	supplier, buyer, user := base, base+1, base+2
	var branch, order, shipment, connection int64
	err = db.InTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO org.organizations (id,name) VALUES ($1,'{"en":"Stryve supplier"}'),($2,'{"en":"Stryve buyer"}')`, supplier, buyer); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO identity.users (id,email,password_hash) VALUES ($1,$2,'test')`, user, fmt.Sprintf("stryve-accept-%d@example.test", base)); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO org.branches (organization_id,name) VALUES ($1,'{"en":"Branch"}') RETURNING id`, buyer).Scan(&branch); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO commerce.orders (order_number,customer_id,organization_id,branch_id,payment_method,total_amount) VALUES ($1,$2,$3,$4,'stryve',1234.55) RETURNING id`, fmt.Sprint(base), user, buyer, branch).Scan(&order); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO commerce.order_shipments (order_id,organization_id,shipment_number,total_amount) VALUES ($1,$2,$3,1234.55) RETURNING id`, order, supplier, fmt.Sprint(base)+"-1").Scan(&shipment); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO supplierpay.connections (organization_id,connected_by,client_id_hint) VALUES ($1,$2,'test') RETURNING id`, supplier, user).Scan(&connection); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO supplierpay.credential_versions (connection_id,organization_id,version,state,client_id_enc,client_secret_enc,signing_key_enc,key_id,client_id_hint) VALUES ($1,$2,1,'current','a','b','c','test','test')`, connection, supplier)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.InTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
			for _, q := range []string{
				`DELETE FROM river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`,
				`DELETE FROM supplierpay.invoices WHERE supplier_org_id=$1`,
				`DELETE FROM supplierpay.connections WHERE organization_id=$1`,
				`DELETE FROM commerce.order_shipments WHERE organization_id=$1`,
			} {
				if _, err := tx.Exec(ctx, q, supplier); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM commerce.orders WHERE id=$1`, order); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM identity.users WHERE id=$1`, user); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM org.organizations WHERE id IN ($1,$2)`, supplier, buyer)
			return err
		})
	})
	repo := commercepg.NewRepository(db).WithShipmentAcceptedHook(supplierPayAcceptance(cfg, db, log))
	h := ui.NewUIHandler(nil, nil, nil, commerce.NewService(repo, log), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, log)
	actor := authctxtest.ActorForRole("org_owner", rbac.ScopeVendor)
	actor.UserID, actor.OrganizationID, actor.OrgID = user, supplier, supplier
	router := chi.NewRouter()
	router.Post("/vendor/orders/{id}/status", h.VendorOrderStatusSubmit)
	request := httptest.NewRequest(http.MethodPost, "/vendor/orders/"+strconv.FormatInt(shipment, 10)+"/status", strings.NewReader("status=confirmed"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request = request.WithContext(authctx.WithActor(context.Background(), actor))
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() { <-start; router.ServeHTTP(httptest.NewRecorder(), request) })
	wg.Go(func() {
		<-start
		_, _ = h.ErpDecideShipment(context.Background(), erp.ShipmentDecision{OrganizationID: supplier, ShipmentID: shipment, Status: "confirmed", Audit: erp.AuditRecord{Action: "erp.test.accept", EntityType: "shipment", EntityID: fmt.Sprint(shipment), ActorKind: "system"}})
	})
	close(start)
	wg.Wait()
	err = db.InReadTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
		var invoices, jobs int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM supplierpay.invoices WHERE shipment_id=$1 AND status='preparing' AND amount=1234.55`, shipment).Scan(&invoices); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, supplier).Scan(&jobs); err != nil {
			return err
		}
		if invoices != 1 || jobs != 1 {
			t.Errorf("invoices=%d jobs=%d, want one each", invoices, jobs)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Run("negotiation_acceptance_uses_same_hook", func(t *testing.T) {
		err := db.InTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, supplier); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM supplierpay.invoices WHERE shipment_id=$1`, shipment); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE commerce.order_shipments SET status='pending' WHERE id=$1`, shipment); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE commerce.orders SET status='pending',is_negotiation=true,negotiation_status='pending' WHERE id=$1`, order)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.AcceptNegotiation(database.WithTenant(context.Background(), supplier), order, supplier, user, 0); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := db.InReadTx(database.WithTenant(context.Background(), supplier), func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM supplierpay.invoices WHERE shipment_id=$1 AND status='preparing'`, shipment).Scan(&count)
		}); err != nil || count != 1 {
			t.Fatalf("negotiation invoice count=%d err=%v", count, err)
		}
	})
	t.Run("payment_status_tracks_all_shipments", func(t *testing.T) {
		assertStryvePaymentAggregation(t, stryvePaymentFixture{db: db, repo: repo, order: order, supplier: supplier, buyer: buyer, shipment: shipment, user: user})
	})
	t.Run("per_shipment_alternatives", func(t *testing.T) {
		assertShipmentAlternatives(t, stryvePaymentFixture{db: db, repo: repo, order: order, supplier: supplier, buyer: buyer, shipment: shipment, user: user})
	})
	t.Run("payment_changes_reappear_in_ERP", func(t *testing.T) {
		assertPaymentChangedMarker(t, stryvePaymentFixture{db: db, repo: repo, order: order, supplier: supplier, buyer: buyer, shipment: shipment, user: user})
	})
	t.Run("transactional_cancellation_hooks", func(t *testing.T) {
		assertStryveCancellationHooks(t, stryvePaymentFixture{db: db, repo: repo, order: order, supplier: supplier, buyer: buyer, shipment: shipment, user: user}, supplierPayShipmentChanges(cfg, db, log))
	})
}

type stryvePaymentFixture struct {
	db                                     *database.DB
	repo                                   *commercepg.Repository
	order, supplier, buyer, shipment, user int64
}

func assertStryvePaymentAggregation(t *testing.T, f stryvePaymentFixture) {
	t.Helper()
	ctx := database.AsSystem(context.Background())
	var invoiceID, secondShipment int64
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `UPDATE supplierpay.invoices SET status='awaiting_payment',stryve_invoice_id='remote-1' WHERE shipment_id=$1 RETURNING id`, f.shipment).Scan(&invoiceID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO commerce.order_shipments(order_id,organization_id,shipment_number,total_amount) VALUES($1,$2,$3,1.00) RETURNING id`, f.order, f.supplier, fmt.Sprint(f.order)+"-second").Scan(&secondShipment)
	}); err != nil {
		t.Fatal(err)
	}
	jobs := supplierpaypg.NewJobsRepository(f.db)
	svc := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Work: jobs, Orders: supplierpayports.Orders{Commerce: f.repo}})
	jobs.WithOrderPaymentSync(svc.LockPaymentOrder, svc.SyncOrderPayment)
	answer := supplierpay.CheckAnswer{Request: supplierpay.CheckRequest{Source: "job"}, Invoice: supplierpay.Invoice{ID: invoiceID, OrderID: f.order, BuyerOrgID: f.buyer, SupplierOrgID: f.supplier, StryveInvoiceID: "remote-1"}, Paid: true, At: time.Now()}
	if _, err := jobs.ApplyCheck(ctx, answer); err != nil {
		t.Fatal(err)
	}
	assertState := func(want string) {
		t.Helper()
		var status string
		if err := f.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT payment_status FROM commerce.orders WHERE id=$1`, f.order).Scan(&status)
		}); err != nil || status != want {
			t.Fatalf("order payment=%s want=%s err=%v", status, want, err)
		}
	}
	assertState("partially_paid")
	from := "pending"
	if err := f.repo.UpdateShipmentStatusWithWallet(database.WithTenant(ctx, f.supplier), secondShipment, commerce.StatusPending, commerce.StatusConfirmed, commerce.OrderStatusHistory{OrderID: f.order, ShipmentID: &secondShipment, FromStatus: &from, ToStatus: "confirmed", ChangedByUserID: &f.user}, 0, nil); err != nil {
		t.Fatal(err)
	}
	var secondInvoice int64
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET status='awaiting_payment',paid_at=NULL WHERE id=$1`, invoiceID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `UPDATE supplierpay.invoices SET status='awaiting_payment',stryve_invoice_id='remote-2' WHERE shipment_id=$1 RETURNING id`, secondShipment).Scan(&secondInvoice)
	}); err != nil {
		t.Fatal(err)
	}
	second := answer
	second.Invoice.ID = secondInvoice
	second.Invoice.StryveInvoiceID = "remote-2"
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, check := range []supplierpay.CheckAnswer{answer, second} {
		wg.Go(func() { _, err := jobs.ApplyCheck(ctx, check); errs <- err })
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	assertState("paid")
	payments, err := supplierpayports.NewERPPaymentReader(f.db).ReadPayments(ctx, erp.PaymentQuery{OrganizationID: f.buyer, Direction: "purchase", IDs: []int64{f.order}})
	if err != nil || payments[f.order] == nil || len(payments[f.order].Shipments) != 2 || payments[f.order].Amount != "1235.55" || payments[f.order].Status != "paid" {
		t.Fatalf("ERP aggregate=%+v err=%v", payments[f.order], err)
	}
	foreign, err := supplierpayports.NewERPPaymentReader(f.db).ReadPayments(ctx, erp.PaymentQuery{OrganizationID: f.supplier, Direction: "purchase", IDs: []int64{f.order}})
	if err != nil || len(foreign) != 0 {
		t.Fatalf("foreign ERP payment rows=%d err=%v", len(foreign), err)
	}
}
