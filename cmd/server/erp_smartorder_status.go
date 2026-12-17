package main

import (
	"context"
	"errors"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

// SmartOrderStatus implements erp.SmartOrderStatusReader: one run of the
// buyer organization, read under its tenant, with every line's result.
func (a *smartOrderAutopilot) SmartOrderStatus(ctx context.Context, orgID int64, id string) (erp.SmartOrderStatus, error) {
	run, err := a.svc.Get(ctx, orgID, id)
	if err != nil || run == nil || run.OrganizationID != orgID {
		var ae *apperr.Error
		if run == nil || errors.As(err, &ae) {
			return erp.SmartOrderStatus{}, erp.ErrSmartOrderNotFound
		}
		return erp.SmartOrderStatus{}, err
	}

	lines, _, err := a.svc.Results(ctx, run, smartorder.LineFilter{All: true, SortBy: "row", SortOrder: "asc"})
	if err != nil {
		return erp.SmartOrderStatus{}, err
	}
	selections, err := a.repo.ListSelectionsByRun(ctx, orgID, run.ID)
	if err != nil {
		selections = nil
	}

	finished := a.autopilotFinished(ctx, run)
	st := erp.SmartOrderStatus{
		SmartOrderID: run.PublicID, RunNumber: run.RunNumber, Step: run.CurrentStep,
		OrderID: run.OrderID, CreatedAt: run.CreatedAt.UTC(), FinalizedAt: run.FinalizedAt,
		Items: make([]erp.SmartOrderStatusItem, 0, len(lines)),
	}
	if run.EstimatedTotal.IsPositive() {
		total := run.EstimatedTotal.String()
		st.EstimatedNet = &total
	}

	for _, l := range lines {
		if l.ConsolidatedInto != nil {
			continue // merged into another row of the same product
		}
		item := erp.SmartOrderStatusItem{
			Row: l.RowNumber, ProductName: l.RawName, SKU: l.RawSKU, Barcode: l.RawBarcode,
			Quantity: l.EffectiveQty,
		}
		if l.Matched() {
			item.MatchedProductID = l.MatchedProductID
			if l.MatchedProductName != "" {
				name := l.MatchedProductName
				item.MatchedProductName = &name
			}
			basis := l.MatchBasis
			if basis == "" {
				basis = string(l.MatchMethod)
			}
			if basis != "" {
				item.MatchBasis = &basis
			}
			conf := l.MatchConfidence
			item.MatchConfidence = &conf
		}
		ordered := l.Outcome == smartorder.OutcomeOrdered
		switch {
		case ordered && run.OrderID != nil:
			item.Status = "ordered"
			st.OrderedCount++
			if sel, ok := selections[l.ID]; ok {
				if c, cErr := a.repo.GetCandidate(ctx, orgID, sel.CandidateID); cErr == nil && c != nil {
					vendor := c.VendorOrgID
					item.SupplierOrgID = &vendor
					net := c.NetUnitPrice.String()
					item.UnitNetPrice = &net
				}
			}
		case !finished:
			item.Status = "pending"
		default:
			item.Status = "skipped"
			st.SkippedCount++
			reason := l.OutcomeReason
			if reason == "" || l.Outcome != smartorder.OutcomeRemoved {
				reason = string(l.Outcome)
			}
			if reason == "" {
				reason = "unmatched"
			}
			item.Reason = &reason
		}
		st.Items = append(st.Items, item)
	}
	st.ItemCount = len(st.Items)
	st.State = smartOrderState(run, finished, st.OrderedCount, st.SkippedCount)
	if run.FailureReason != "" && run.Status == smartorder.StatusFailed {
		msg := run.FailureReason
		st.Message = &msg
	}
	return st, nil
}

// autopilotFinished reports whether the autopilot has nothing left to do on
// the run: an order exists, the run failed, or the autopilot recorded its
// final word (it always appends a finalize-stage event when it stops).
func (a *smartOrderAutopilot) autopilotFinished(ctx context.Context, run *smartorder.Run) bool {
	if run.OrderID != nil || run.Status == smartorder.StatusFailed {
		return true
	}
	if run.Status != smartorder.StatusCompleted {
		return false
	}
	events, err := a.svc.Events(ctx, run.ID, 0)
	if err != nil {
		return false
	}
	for _, e := range events {
		if e.Stage == smartorder.StageFinalize {
			return true
		}
	}
	return false
}

// smartOrderState folds a run's status and its lines into the ERP's state.
func smartOrderState(run *smartorder.Run, finished bool, ordered, skipped int) string {
	switch run.Status {
	case smartorder.StatusFailed:
		return erp.SmartOrderStateFailed
	case smartorder.StatusDraft, smartorder.StatusMapping:
		// The autopilot did not start; a person finishes it on the website.
		return erp.SmartOrderStateNeedsReview
	}
	if run.OrderID != nil {
		if skipped > 0 {
			return erp.SmartOrderStatePartiallyOrdered
		}
		return erp.SmartOrderStateOrdered
	}
	if finished {
		return erp.SmartOrderStateNotOrdered
	}
	_ = ordered
	return erp.SmartOrderStateProcessing
}
