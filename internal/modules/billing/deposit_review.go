package billing

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// DepositReviewTimeLayout is the wire format of a deposit's updated_at in the
// admin approve form. Postgres keeps microseconds, so the value round-trips.
const DepositReviewTimeLayout = time.RFC3339Nano

// DepositReviewPin is what the admin saw when they reviewed a pending deposit:
// the amount and the row's updated_at. Approval refuses to credit anything else
// (audit H2): the owner can edit a pending deposit until the moment it is locked.
type DepositReviewPin struct {
	Amount    money.Amount
	UpdatedAt time.Time
}

// FormatDepositReviewTime renders updated_at for the approve form.
func FormatDepositReviewTime(t time.Time) string {
	return t.UTC().Format(DepositReviewTimeLayout)
}

// ParseDepositReviewPin reads the reviewed amount and updated_at sent by the
// approve form. Both are required: an approval without them is refused.
func ParseDepositReviewPin(amountRaw, updatedAtRaw string) (DepositReviewPin, error) {
	amountRaw = strings.TrimSpace(amountRaw)
	updatedAtRaw = strings.TrimSpace(updatedAtRaw)
	if amountRaw == "" || updatedAtRaw == "" {
		return DepositReviewPin{}, apperr.Validation("deposit.review_pin_required",
			"بيانات المراجعة ناقصة. أعد تحميل الصفحة وراجع الإيداع مرة أخرى. The reviewed amount and timestamp are missing; reload the page and review the deposit again.", nil)
	}
	amount, err := money.Parse(amountRaw)
	if err != nil {
		return DepositReviewPin{}, apperr.Validation("deposit.review_pin_invalid",
			"قيمة المبلغ المراجَع غير صالحة. The reviewed amount is not valid.", nil)
	}
	updatedAt, err := time.Parse(DepositReviewTimeLayout, updatedAtRaw)
	if err != nil {
		return DepositReviewPin{}, apperr.Validation("deposit.review_pin_invalid",
			"توقيت المراجعة غير صالح. The reviewed timestamp is not valid.", nil)
	}
	return DepositReviewPin{Amount: amount, UpdatedAt: updatedAt}, nil
}

// Check refuses with a conflict when the locked row no longer matches what the
// admin reviewed. Timestamps are compared at Postgres precision (microseconds).
func (p DepositReviewPin) Check(amount money.Amount, updatedAt time.Time) error {
	if p.Amount.Minor() != amount.Minor() {
		return apperr.Conflict("deposit.changed_since_review", fmt.Sprintf(
			"تم تعديل مبلغ الإيداع بعد مراجعتك (راجعت %s والمبلغ الحالي %s). أعد مراجعة الطلب قبل الاعتماد. The deposit amount changed after your review (reviewed %s, now %s); review it again before approving.",
			p.Amount.String(), amount.String(), p.Amount.String(), amount.String()))
	}
	if !p.UpdatedAt.Truncate(time.Microsecond).Equal(updatedAt.Truncate(time.Microsecond)) {
		return apperr.Conflict("deposit.changed_since_review",
			"تم تعديل طلب الإيداع بعد مراجعتك. أعد مراجعة الطلب قبل الاعتماد. The deposit request changed after your review; review it again before approving.")
	}
	return nil
}

// MaskDestination hides a withdrawal destination (bank account, wallet number,
// InstaPay handle) for logs, keeping only the last four digits (audit L9).
func MaskDestination(dest string) string {
	digits := make([]rune, 0, len(dest))
	for _, r := range dest {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
		}
	}
	if len(digits) < 8 {
		return "****"
	}
	return "****" + string(digits[len(digits)-4:])
}
