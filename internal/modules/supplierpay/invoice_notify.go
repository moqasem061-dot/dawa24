package supplierpay

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

func (s *InvoiceService) notifyInvoice(ctx context.Context, work InvoiceWork, event Event, code string) {
	if s.Notifier == nil {
		return
	}
	vars := map[string]string{"order_number": work.OrderNumber, "shipment_number": work.ShipmentNumber, "amount": work.Amount.String()}
	if event == EventConnectionFailing {
		vars["reason_ar"], vars["reason_en"] = i18n.T(i18n.AR, "supplierpay.invoice.retry_reason"), i18n.T(i18n.EN, "supplierpay.invoice.retry_reason")
		if code == "signature_rejected" {
			vars["reason_ar"], vars["reason_en"] = i18n.T(i18n.AR, "supplierpay.invoice.signature_reason"), i18n.T(i18n.EN, "supplierpay.invoice.signature_reason")
		}
		if code == "cancel_failed" {
			vars["reason_ar"], vars["reason_en"] = i18n.T(i18n.AR, "supplierpay.cancel.retry_reason"), i18n.T(i18n.EN, "supplierpay.cancel.retry_reason")
		}
		s.notifyInvoiceGroup(ctx, work.SupplierOrgID, PermManage, event, vars)
		s.notifyInvoiceGroup(ctx, 0, "platform.payment.stryve.manage", event, vars)
		return
	}
	if err := s.Notifier.Notify(ctx, Notice{Event: event, UserID: work.BuyerUserID, OrganizationID: work.BuyerOrgID, Permission: "pharmacy.order.view", Vars: vars}); err != nil {
		s.Log.WarnContext(ctx, "supplierpay: invoice notice failed", "invoice_id", work.ID, "error", err)
	}
	if event == EventPaid || event == EventRefundDue {
		s.notifyInvoiceGroup(ctx, work.SupplierOrgID, "vendor.order.view", event, vars)
	}
}

func (s *InvoiceService) notifyInvoiceGroup(ctx context.Context, orgID int64, permission string, event Event, vars map[string]string) {
	if s.Dir == nil {
		return
	}
	people, err := s.Dir.MembersWith(ctx, orgID, permission)
	if err != nil {
		s.Log.WarnContext(ctx, "supplierpay: invoice notice recipients unavailable", "organization_id", orgID, "error", err)
		return
	}
	for _, person := range people {
		if err := s.Notifier.Notify(ctx, Notice{Event: event, UserID: person.UserID, Email: person.Email, OrganizationID: orgID, Permission: permission, Vars: vars}); err != nil {
			s.Log.WarnContext(ctx, "supplierpay: invoice group notice failed", "organization_id", orgID, "error", err)
		}
	}
}
