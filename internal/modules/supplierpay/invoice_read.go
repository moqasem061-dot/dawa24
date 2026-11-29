package supplierpay

import (
	"context"
	"errors"
)

type ReturnLookup struct {
	BuyerOrgID    int64
	BoundBranchID *int64
	Hash          []byte
}
type InvoiceReadRepository interface {
	BuyerInvoice(context.Context, int64, string) (*InvoiceWork, error)
	ConsumeReturn(context.Context, ReturnLookup) (*InvoiceWork, error)
	BuyerOrderInvoices(context.Context, int64, int64) ([]Invoice, error)
}

type SupplierInvoiceReader interface {
	NeedsConnection(context.Context, int64, int64) (bool, error)
	SupplierInvoices(context.Context, int64, []int64) ([]Invoice, error)
}

var ErrInvoiceUnavailable = errors.New("supplierpay: invoice unavailable")

func (s *InvoiceService) PayLink(invoice InvoiceWork) (string, error) {
	if invoice.Status != StatusAwaitingPayment || invoice.CancelRequestedAt != nil {
		return "", ErrInvoiceUnavailable
	}
	return ValidatePayURL(invoice.RedirectURL, s.PayHosts)
}
