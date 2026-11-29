package supplierpay

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"strings"
	"time"
	"unicode/utf8"
)

type AdminSignal struct {
	OrganizationID int64
	SupplierName   i18n.Text
	Kind, Outcome  string
	At             time.Time
}
type AdminAmountReview struct {
	ID                                  int64
	SupplierName                        i18n.Text
	OrderNumber, ShipmentNumber, Amount string
}

func (s *AdminService) ClearAmountReview(ctx context.Context, invoiceID, actorID int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if invoiceID <= 0 || actorID <= 0 || reason == "" || utf8.RuneCountInString(reason) > 500 {
		return apperr.Validation("supplierpay.amount_review.reason", "اكتب سبب المراجعة حتى 500 حرف. Enter a review reason up to 500 characters.", nil)
	}
	return s.Repo.ClearAmountReview(ctx, invoiceID, actorID, reason)
}
