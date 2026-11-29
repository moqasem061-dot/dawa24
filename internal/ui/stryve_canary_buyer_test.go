package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	commercepg "github.com/moqasem061-dot/dawa24/internal/modules/commerce/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx/authctxtest"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
)

type canaryBuyerFixture struct {
	db             *database.DB
	supplier, user int64
	connections    *supplierpay.ConnectionService
	box            *secretbox.Box
	client         stryve.Client
	server         *fake.Server
	surface        *leakSurface
	handler        *UIHandler
}

func canaryBuyerSurfaces(t *testing.T, f canaryBuyerFixture) {
	t.Helper()
	ctx := database.AsSystem(context.Background())
	buyer := f.supplier + 1
	var branch, order, shipment int64
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO org.organizations(id,name) VALUES($1,'{"en":"Canary buyer"}')`, buyer); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO org.branches(organization_id,name) VALUES($1,'{"en":"Canary branch"}') RETURNING id`, buyer).Scan(&branch); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO commerce.orders(order_number,customer_id,organization_id,branch_id,payment_method,total_amount) VALUES($1,$2,$3,$4,'stryve',125.10) RETURNING id`, fmt.Sprint(f.supplier), f.user, buyer, branch).Scan(&order); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO commerce.order_shipments(order_id,organization_id,shipment_number,status,total_amount) VALUES($1,$2,$3,'confirmed',125.10) RETURNING id`, order, f.supplier, fmt.Sprint(f.supplier)+"-1").Scan(&shipment)
	}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, f.supplier); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM supplierpay.invoices WHERE order_id=$1`, order); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM commerce.orders WHERE id=$1`, order); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM org.organizations WHERE id=$1`, buyer)
			return err
		})
	}()
	repo := supplierpaypg.NewRepository(f.db)
	jobs := supplierpaypg.NewJobsRepository(f.db)
	svc := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Repo: repo, Read: repo, Work: jobs, Box: f.box, Queue: queue.NewLazyEnqueuer(f.db, f.connections.Log), Vault: f.connections.Vault(), Client: f.client, BaseURL: "https://dawa24.example", PayHosts: []string{"pay.stryve.example"}, Enabled: func(context.Context) bool { return true }, Notifier: f.connections.Notifier, Log: f.connections.Log})
	svc.Dir = f.connections.Dir
	signalsRepo := supplierpaypg.NewWebhookRepository(f.db, svc.Queue)
	svc.Signals = &supplierpay.SignalService{Repo: signalsRepo, Clock: svc.Clock, Keys: svc.Vault.SignalKeys, Invoices: svc}
	oldConnectionInvoices, oldCallbacks := f.connections.Invoices, f.connections.Callbacks
	f.connections.Invoices = svc
	f.connections.Callbacks = repo
	defer func() { f.connections.Invoices = oldConnectionInvoices; f.connections.Callbacks = oldCallbacks }()
	svc.Numbers = &supplierpay.BuyerNumberService{Repo: repo, Client: f.client, Vault: f.connections.Vault(), Clock: svc.Clock, PayHosts: svc.PayHosts}
	svc.SupplierRead = repo
	adminService := supplierpay.NewAdminService(supplierpay.AdminDeps{Repo: supplierpaypg.NewAdminRepository(f.db), Invoices: svc})
	f.server.SetStryveUser("01012345678", true)
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE org.branches SET phone='01012345678' WHERE id=$1`, branch)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	f.server.PayHost = "pay.stryve.example"
	if err := f.db.InTx(database.WithTenant(context.Background(), f.supplier), func(ctx context.Context, tx pgx.Tx) error {
		return svc.OnShipmentAccepted(ctx, tx, supplierpay.ShipmentInfo{ShipmentID: shipment, ShipmentNumber: fmt.Sprint(f.supplier) + "-1", SupplierOrgID: f.supplier, BuyerOrgID: buyer, BuyerBranchID: branch, OrderID: order, PaymentMethod: "stryve", TotalAmount: money.FromMinor(12510)})
	}); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := f.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT args FROM river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, f.supplier).Scan(&raw)
	}); err != nil {
		t.Fatal(err)
	}
	f.surface.add("encrypted create job", string(raw))
	var args queue.SupplierPayCreateInvoiceArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	if err := svc.CreateInvoice(database.WithTenant(context.Background(), f.supplier), args); err != nil {
		t.Fatal(err)
	}
	var publicID string
	if err := f.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT public_id::text FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&publicID)
	}); err != nil {
		t.Fatal(err)
	}
	h := f.handler
	oldInvoices := h.supplierInvoices
	oldAdmin := h.supplierAdmin
	h.supplierAdmin = adminService
	defer func() { h.supplierAdmin = oldAdmin }()
	oldCommerce := h.commSvc
	h.supplierInvoices = svc
	h.commSvc = commerce.NewService(commercepg.NewRepository(f.db), f.connections.Log)
	defer func() { h.supplierInvoices = oldInvoices; h.commSvc = oldCommerce }()
	actor := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	actor.UserID = f.user
	actor.OrganizationID = buyer
	actor.OrgID = buyer
	router := chi.NewRouter()
	h.registerCustomerStryveRoutes(router)
	router.Get("/orders/{id}", h.CustomerOrderDetailPage)
	router.Get("/vendor/orders/{id}", h.VendorOrderDetailPage)
	h.registerAdminStryveRoutes(router)
	h.RegisterStryveWebhookRoutes(router)
	callbackURL, err := f.connections.ChangeCallback(database.WithTenant(context.Background(), f.supplier), supplierpay.Actor{UserID: f.user, OrganizationID: f.supplier}, supplierpay.StepUp{CurrentPassword: canaryPassword}, false)
	if err != nil {
		t.Fatal(err)
	}
	callbackToken := callbackURL[strings.LastIndex(callbackURL, "/")+1:]
	const signalCanary = "CANARY-signal-signature-N8b7"
	f.surface.forbidden = append(f.surface.forbidden, callbackURL, callbackToken, signalCanary)
	callbackReq := httptest.NewRequest("POST", "/webhooks/stryve/"+callbackToken, strings.NewReader("signed_field_names=amount&amount=12510&signature="+signalCanary))
	callbackReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	callbackAnswer := httptest.NewRecorder()
	router.ServeHTTP(callbackAnswer, callbackReq)
	if callbackAnswer.Code != 400 {
		t.Fatalf("canary bad callback status=%d", callbackAnswer.Code)
	}
	f.surface.addResponse("callback answer", callbackAnswer)
	if err := f.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var receipts string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(r))::text,'[]') FROM supplierpay.callback_receipts r WHERE organization_id=$1`, f.supplier).Scan(&receipts); err != nil {
			return err
		}
		f.surface.add("signal receipts", receipts)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"ar", "en"} {
		for _, action := range []struct{ method, path string }{{"POST", "/customer/orders/" + publicID + "/stryve/pay"}, {"GET", "/customer/orders/" + publicID + "/stryve/go"}, {"GET", fmt.Sprintf("/orders/%d", order)}} {
			req := httptest.NewRequest(action.method, action.path+"?lang="+lang, nil).WithContext(authctx.WithActor(context.Background(), actor))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != 200 && w.Code != 303 {
				t.Fatalf("canary buyer surface %s status=%d", action.path, w.Code)
			}
			f.surface.addResponse("buyer "+action.path+lang, w)
		}
		cart := &commerce.Cart{Items: []*commerce.CartItem{{OrganizationID: f.supplier, SupplierName: i18n.Text{"en": "Supplier", "ar": "مورد"}, UnitPrice: money.FromMinor(12510), Quantity: 1}}}
		w := httptest.NewRecorder()
		h.renderPage(authctx.WithActor(context.Background(), actor), w, "render canary checkout", pages.CustomerCheckoutWithExtras(cart, nil, nil, []*billing.PlatformPaymentMethod{{ID: "stryve", IsActive: true, IsCheckoutEnabled: true}}, nil, lang, "rtl", pages.CheckoutExtras{StryveAvailable: true}))
		f.surface.addResponse("buyer checkout "+lang, w)
		vendorActor := authctxtest.ActorForRole("org_owner", rbac.ScopeVendor)
		vendorActor.UserID, vendorActor.OrganizationID, vendorActor.OrgID = f.user, f.supplier, f.supplier
		vendorReq := httptest.NewRequest("GET", fmt.Sprintf("/vendor/orders/%d?lang=%s", shipment, lang), nil).WithContext(authctx.WithActor(context.Background(), vendorActor))
		vendorPage := httptest.NewRecorder()
		router.ServeHTTP(vendorPage, vendorReq)
		if vendorPage.Code != 200 {
			t.Fatalf("canary supplier payment page status=%d", vendorPage.Code)
		}
		f.surface.addResponse("supplier payment page "+lang, vendorPage)
		adminActor := authctxtest.ActorForRole("super_admin", rbac.ScopeAdmin)
		adminActor.UserID = f.user
		adminReq := httptest.NewRequest("GET", adminStryvePath+"?lang="+lang, nil).WithContext(authctx.WithActor(context.Background(), adminActor))
		adminPage := httptest.NewRecorder()
		router.ServeHTTP(adminPage, adminReq)
		if adminPage.Code != 200 {
			t.Fatalf("admin canary page status=%d", adminPage.Code)
		}
		f.surface.addResponse("admin Stryve page "+lang, adminPage)
		if strings.Contains(vendorPage.Body.String(), "01012345678") || strings.Contains(vendorPage.Body.String(), "https://pay.stryve.example") {
			t.Fatal("buyer payment link/number visible to supplier")
		}
	}
	token, err := f.box.Decrypt(args.ReturnTokenKeyID, args.ReturnTokenEnc, supplierpay.ReturnTokenAAD(args.SupplierOrgID, args.InvoiceID))
	if err != nil {
		t.Fatal(err)
	}
	f.surface.assertNoCanary(t, string(token))
}
