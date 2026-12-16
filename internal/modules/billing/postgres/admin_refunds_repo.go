package postgres

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// AdminRefundTransaction creates a compensating refund transaction in the wallet ledger
// with the opposite sign of the original (a credit is debited back, a debit is
// credited back), links to the original transaction via reverses_transaction_id,
// and ensures idempotency and audit logging inside a single transaction.
func (r *Repository) AdminRefundTransaction(
	ctx context.Context,
	transactionID int64,
	reason string,
	actorID int64,
) (*billing.WalletTransaction, error) {
	if transactionID <= 0 {
		return nil, apperr.Validation("transaction.invalid_id", "Invalid transaction ID.", nil)
	}
	if reason == "" {
		return nil, apperr.Validation("refund.reason_required", "A reason is required to issue a refund.", nil)
	}

	var refundRecord *billing.WalletTransaction

	err := r.db.InTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		// 1. Fetch original transaction FOR UPDATE
		var (
			origID                int64
			walletID              int64
			origTypeStr           string
			origAmount            money.Amount
			origBalanceAfter      money.Amount
			origRefType           *string
			origRefID             *int64
			origDesc              *string
			origCreatedAt         time.Time
			reversesTransactionID *int64
		)

		err := tx.QueryRow(txCtx, `
			SELECT id, wallet_id, type, amount, balance_after, reference_type, reference_id, description, created_at, reverses_transaction_id
			FROM billing.wallet_transactions
			WHERE id = $1
			FOR UPDATE;
		`, transactionID).Scan(
			&origID, &walletID, &origTypeStr, &origAmount, &origBalanceAfter,
			&origRefType, &origRefID, &origDesc, &origCreatedAt, &reversesTransactionID,
		)
		if err != nil {
			if database.IsNotFound(err) {
				return apperr.NotFound("wallet_transaction")
			}
			return fmt.Errorf("read original transaction: %w", err)
		}

		// 2. Validate original transaction eligibility
		origType := billing.TransactionType(origTypeStr)
		if origType == billing.TxRefund {
			return apperr.Validation("transaction.cannot_refund_refund", "Cannot refund a refund transaction.", nil)
		}

		// 3. Check idempotency: ensure this transaction has not already been refunded
		var existingRefundID int64
		err = tx.QueryRow(txCtx, `
			SELECT id FROM billing.wallet_transactions
			WHERE reverses_transaction_id = $1
			LIMIT 1;
		`, transactionID).Scan(&existingRefundID)
		if err == nil {
			return apperr.Conflict("transaction.already_refunded", fmt.Sprintf("This transaction #%d has already been refunded by transaction #%d.", transactionID, existingRefundID))
		} else if !database.IsNotFound(err) {
			return fmt.Errorf("check existing refund: %w", err)
		}

		// 4. The compensating row has the opposite sign of the original (audit
		// M1): a credit such as an approved deposit is debited back out, a debit
		// such as an order charge is credited back in. refundAmount is the size.
		refundAmount := origAmount.Abs()
		if refundAmount.Minor() <= 0 {
			return apperr.Validation("refund.zero_amount", "لا يمكن عكس حركة قيمتها صفر. Original transaction has zero amount and cannot be reversed.", nil)
		}

		// 4b. An order debit may already have been returned through the order
		// (cancellation or refund). Lock the wallet and refuse a reversal the
		// order's remaining net debit cannot cover (Batch 1B, S03).
		if origType == billing.TxWithdrawal && origRefType != nil && *origRefType == "order" && origRefID != nil {
			remaining, rErr := lockedOrderRemaining(txCtx, tx, walletID, *origRefID)
			if rErr != nil {
				return fmt.Errorf("read order net debit: %w", rErr)
			}
			if remaining.Minor() < refundAmount.Minor() {
				return apperr.Conflict("transaction.already_refunded", fmt.Sprintf("This transaction #%d was already returned through its order.", transactionID))
			}
		}

		// 5. Lock the wallet, read the balance and the money held by pending
		// withdrawals, and plan the reversal. A debit that would take the wallet
		// negative (or into held funds) is refused and nothing is written.
		if err := lockWalletRow(txCtx, tx, walletID); err != nil {
			return err
		}
		currentBalance, err := r.latestBalance(txCtx, tx, walletID)
		if err != nil {
			return fmt.Errorf("read current wallet balance: %w", err)
		}
		pending := money.Zero
		if origAmount.IsPositive() {
			if pending, err = r.pendingWithdrawals(txCtx, tx, walletID); err != nil {
				return fmt.Errorf("read pending withdrawals: %w", err)
			}
		}
		plan, err := billing.PlanReversal(origAmount, currentBalance, pending)
		if err != nil {
			return err
		}
		nextBalance := plan.NextBalance

		// 6. Insert compensating refund ledger row
		refundDesc := fmt.Sprintf("استرداد معاملة #TX-%d: %s", transactionID, reason)
		var tRec billing.WalletTransaction
		var txTypeStr string
		var refBy *int64
		if actorID > 0 {
			refBy = &actorID
		}

		err = tx.QueryRow(txCtx, `
			INSERT INTO billing.wallet_transactions (
				wallet_id, type, amount, balance_after, reference_type, reference_id, description,
				reverses_transaction_id, refunded_by, refunded_at, created_at
			) VALUES (
				$1, 'refund', $2, $3, 'refund', $4, $5,
				$6, $7, now(), now()
			)
			RETURNING id, wallet_id, type, amount, balance_after, reference_type, reference_id, description, created_at,
			          reverses_transaction_id, refunded_by, refunded_at;
		`, walletID, plan.Delta, nextBalance, transactionID, refundDesc, transactionID, refBy).Scan(
			&tRec.ID, &tRec.WalletID, &txTypeStr, &tRec.Amount, &tRec.BalanceAfter,
			&tRec.ReferenceType, &tRec.ReferenceID, &tRec.Description, &tRec.CreatedAt,
			&tRec.ReversesTransactionID, &tRec.RefundedBy, &tRec.RefundedAt,
		)
		if err != nil {
			return fmt.Errorf("insert compensating refund transaction: %w", err)
		}
		tRec.Type = billing.TransactionType(txTypeStr)
		refundRecord = &tRec

		// 7. If original was associated with a deposit request, update deposit request status
		if origRefType != nil && *origRefType == "deposit_approval" && origRefID != nil {
			_ = database.SoftExec(txCtx, tx, `
				UPDATE billing.wallet_deposits
				SET status = 'refunded', refunded_by = $1, refunded_at = now(), refund_transaction_id = $2, updated_at = now()
				WHERE id = $3;
			`, refBy, tRec.ID, *origRefID)
		} else {
			// Check if any deposit references this transaction
			_ = database.SoftExec(txCtx, tx, `
				UPDATE billing.wallet_deposits
				SET status = 'refunded', refunded_by = $1, refunded_at = now(), refund_transaction_id = $2, updated_at = now()
				WHERE transaction_id = $3;
			`, refBy, tRec.ID, transactionID)
		}

		// 8. Write audit row (WO-17)
		return database.WriteAudit(txCtx, tx, database.AuditEntry{
			ActorUserID: actorID,
			Action:      "billing.wallet.refunded",
			EntityType:  "billing.wallet_transaction",
			EntityID:    strconv.FormatInt(transactionID, 10),
			Before: map[string]string{
				"balance":        currentBalance.String(),
				"transaction_id": strconv.FormatInt(transactionID, 10),
				"type":           string(origType),
				"amount":         origAmount.String(),
			},
			After: map[string]string{
				"balance":               nextBalance.String(),
				"refund_amount":         plan.Delta.String(),
				"refund_transaction_id": strconv.FormatInt(tRec.ID, 10),
				"reverses_transaction":  strconv.FormatInt(transactionID, 10),
				"reason":                reason,
			},
		})
	})

	if err != nil {
		return nil, err
	}
	return refundRecord, nil
}

// AdminRefundDeposit refunds an approved deposit request and creates a compensating refund transaction.
func (r *Repository) AdminRefundDeposit(
	ctx context.Context,
	depositID int64,
	reason string,
	actorID int64,
) (*billing.WalletDeposit, *billing.WalletTransaction, error) {
	if depositID <= 0 {
		return nil, nil, apperr.Validation("deposit.invalid_id", "Invalid deposit request ID.", nil)
	}
	if reason == "" {
		return nil, nil, apperr.Validation("refund.reason_required", "A reason is required to issue a refund.", nil)
	}

	var dep billing.WalletDeposit
	var txID *int64

	err := r.db.InReadTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		var statusStr string
		err := tx.QueryRow(txCtx, `
			SELECT id, public_id::text, wallet_id, user_id, organization_id, amount, currency,
			       payment_method, reference_number, status, transaction_id, created_at, updated_at
			FROM billing.wallet_deposits
			WHERE id = $1;
		`, depositID).Scan(
			&dep.ID, &dep.PublicID, &dep.WalletID, &dep.UserID, &dep.OrganizationID, &dep.Amount, &dep.Currency,
			&dep.PaymentMethod, &dep.ReferenceNumber, &statusStr, &txID, &dep.CreatedAt, &dep.UpdatedAt,
		)
		if err != nil {
			if database.IsNotFound(err) {
				return apperr.NotFound("deposit_request")
			}
			return err
		}
		dep.Status = billing.DepositStatus(statusStr)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}

	if dep.Status == billing.DepositRefunded {
		return nil, nil, apperr.Conflict("deposit.already_refunded", "This deposit has already been refunded.")
	}
	if dep.Status != billing.DepositApproved {
		return nil, nil, apperr.Validation("deposit.not_approved", "Only approved deposits can be refunded.", nil)
	}
	if txID == nil || *txID <= 0 {
		return nil, nil, apperr.Validation("deposit.no_transaction", "This deposit has no associated transaction record.", nil)
	}

	// Refund the associated transaction
	refundTx, err := r.AdminRefundTransaction(ctx, *txID, reason, actorID)
	if err != nil {
		return nil, nil, err
	}

	dep.Status = billing.DepositRefunded
	dep.RefundTransactionID = &refundTx.ID
	dep.RefundedBy = &actorID
	now := time.Now()
	dep.RefundedAt = &now

	return &dep, refundTx, nil
}
