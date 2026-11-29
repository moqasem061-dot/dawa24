package supplierpay

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"strings"
	"unicode/utf8"
)

type RefundRequest struct {
	PublicID                               string
	SupplierOrgID, BuyerOrgID, ActorUserID int64
	BoundBranchID                          *int64
	Reference, Action                      string
}
type RefundRepository interface {
	RefundAction(context.Context, RefundRequest) (*InvoiceWork, error)
}
type RefundService struct {
	Invoices *InvoiceService
	Repo     RefundRepository
}

func (s *RefundService) MarkRefunded(ctx context.Context, in RefundRequest) error {
	in.Reference = strings.TrimSpace(in.Reference)
	if utf8.RuneCountInString(in.Reference) > 100 {
		return apperr.Validation("supplierpay.refund.reference", "مرجع الاسترداد لا يتجاوز 100 حرف. Refund reference must be at most 100 characters.", nil)
	}
	in.Action = "refunded"
	work, err := s.Repo.RefundAction(ctx, in)
	if err != nil || work == nil {
		return err
	}
	s.Invoices.notifyInvoice(ctx, *work, EventRefunded, "")
	return nil
}

func (s *RefundService) ReportNotReceived(ctx context.Context, in RefundRequest) error {
	in.Action = "disputed"
	work, err := s.Repo.RefundAction(ctx, in)
	if err != nil || work == nil {
		return err
	}
	s.Invoices.notifyInvoiceGroup(ctx, 0, "platform.payment.stryve.manage", EventRefundDisputed, map[string]string{"order_number": work.OrderNumber, "shipment_number": work.ShipmentNumber, "amount": work.Amount.String()})
	return nil
}
