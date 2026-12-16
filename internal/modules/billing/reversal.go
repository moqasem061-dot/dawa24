package billing

import (
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// ReversalPlan is the ledger effect of an admin reversal ("refund") of one
// wallet transaction.
type ReversalPlan struct {
	Delta       money.Amount // signed amount of the compensating row
	NextBalance money.Amount // wallet balance after the compensating row
}

// PlanReversal undoes a ledger row with the opposite sign (audit M1): a credit
// (positive row, e.g. an approved deposit) is debited back out of the wallet, a
// debit (negative row, e.g. an order charge) is credited back in.
//
// A debit is refused rather than taking the wallet negative or into money held
// by pending withdrawals. balance and pendingWithdrawals must be read under the
// wallet lock.
func PlanReversal(original, balance, pendingWithdrawals money.Amount) (ReversalPlan, error) {
	if original.IsZero() {
		return ReversalPlan{}, apperr.Validation("refund.zero_amount",
			"لا يمكن عكس حركة قيمتها صفر. Original transaction has zero amount and cannot be reversed.", nil)
	}
	delta, err := money.Zero.Sub(original)
	if err != nil {
		return ReversalPlan{}, apperr.Internal(err)
	}
	next, err := balance.Add(delta)
	if err != nil {
		return ReversalPlan{}, apperr.Internal(err)
	}
	if delta.IsNegative() {
		if next.IsNegative() {
			return ReversalPlan{}, apperr.Conflict("refund.insufficient_balance",
				"رصيد المحفظة لا يكفي لعكس هذه الحركة دون أن يصبح سالباً. The wallet balance cannot cover this reversal without going negative.")
		}
		available, err := balance.Sub(pendingWithdrawals)
		if err != nil {
			return ReversalPlan{}, apperr.Internal(err)
		}
		if available.Minor() < -delta.Minor() {
			return ReversalPlan{}, apperr.Conflict("refund.insufficient_balance",
				"الرصيد المتاح لا يكفي لعكس هذه الحركة لوجود طلبات سحب معلقة. The available balance cannot cover this reversal because of pending withdrawals.")
		}
	}
	return ReversalPlan{Delta: delta, NextBalance: next}, nil
}
