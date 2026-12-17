package erp

import (
	"context"
	"errors"
	"testing"
)

// statusDrafter is a drafter that also reads runs back, as the composition
// root's drafter does once the autopilot is wired.
type statusDrafter struct {
	fakeDrafter
	status   SmartOrderStatus
	err      error
	gotOrg   int64
	gotID    string
	autoStep int
}

func (d *statusDrafter) Draft(ctx context.Context, req SmartOrderDraftRequest) (SmartOrderDraft, error) {
	out, err := d.fakeDrafter.Draft(ctx, req)
	if err == nil && d.autoStep > 0 {
		out.State, out.Step = "queued", d.autoStep
	}
	return out, err
}

func (d *statusDrafter) SmartOrderStatus(_ context.Context, orgID int64, id string) (SmartOrderStatus, error) {
	d.gotOrg, d.gotID = orgID, id
	return d.status, d.err
}

func statusFixture(t *testing.T, d *statusDrafter) *Service {
	t.Helper()
	svc, _, _ := smartOrderFixture(t)
	svc.ports.SmartOrders = d
	return svc
}

func TestGetSmartOrderReadsTheKeysOrganization(t *testing.T) {
	d := &statusDrafter{status: SmartOrderStatus{SmartOrderID: "abc", State: SmartOrderStateOrdered}}
	svc := statusFixture(t, d)
	p := smartOrderPrincipal()
	st, err := svc.GetSmartOrder(context.Background(), p, " abc ")
	if err != nil {
		t.Fatal(err)
	}
	if d.gotOrg != p.OrganizationID || d.gotID != "abc" {
		t.Fatalf("read org %d id %q, want org %d id abc", d.gotOrg, d.gotID, p.OrganizationID)
	}
	if st.State != SmartOrderStateOrdered || st.Items == nil {
		t.Fatalf("status = %+v (items must be an empty list, not null)", st)
	}
}

func TestGetSmartOrderNeedsTheScope(t *testing.T) {
	svc := statusFixture(t, &statusDrafter{})
	p := smartOrderPrincipal()
	p.Scopes = []string{ScopeOrdersRead}
	_, err := svc.GetSmartOrder(context.Background(), p, "abc")
	var e *Error
	if !errors.As(err, &e) || e.Code != "ERP_SCOPE_MISSING" {
		t.Fatalf("err = %v, want ERP_SCOPE_MISSING", err)
	}
}

func TestGetSmartOrderUnknownIsNotFound(t *testing.T) {
	svc := statusFixture(t, &statusDrafter{err: ErrSmartOrderNotFound})
	_, err := svc.GetSmartOrder(context.Background(), smartOrderPrincipal(), "nope")
	var e *Error
	if !errors.As(err, &e) || e.Code != "ERP_NOT_FOUND" || e.Status != 404 {
		t.Fatalf("err = %v, want ERP_NOT_FOUND 404", err)
	}
}

func TestGetSmartOrderRejectsABadID(t *testing.T) {
	svc := statusFixture(t, &statusDrafter{})
	for _, id := range []string{"", "   ", string(make([]byte, 65))} {
		_, err := svc.GetSmartOrder(context.Background(), smartOrderPrincipal(), id)
		var e *Error
		if !errors.As(err, &e) || e.Code != "ERP_VALIDATION" {
			t.Fatalf("id %q: err = %v, want ERP_VALIDATION", id, err)
		}
	}
}

func TestGetSmartOrderWithoutReaderIsUnavailable(t *testing.T) {
	svc, _, _ := smartOrderFixture(t) // fakeDrafter has no SmartOrderStatus
	_, err := svc.GetSmartOrder(context.Background(), smartOrderPrincipal(), "abc")
	var e *Error
	if !errors.As(err, &e) || e.Code != "ERP_UNAVAILABLE" {
		t.Fatalf("err = %v, want ERP_UNAVAILABLE", err)
	}
}

func TestAutomaticSmartOrderContinuesOnProgressPage(t *testing.T) {
	svc := statusFixture(t, &statusDrafter{autoStep: 3})
	res, err := svc.CreateSmartOrder(context.Background(), smartOrderPrincipal(), smartOrderRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.Row.State != "queued" || res.Row.Step != 3 {
		t.Fatalf("row = %+v", res.Row)
	}
	if want := "https://dawa24.example/customer/smart-order/0b0f9c1e-0000-4000-8000-000000000001/progress"; res.Row.ContinueURL != want {
		t.Fatalf("continueUrl = %q, want %q", res.Row.ContinueURL, want)
	}
}
