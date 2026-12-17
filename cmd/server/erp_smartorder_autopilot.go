package main

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder"
	"github.com/moqasem061-dot/dawa24/internal/modules/smartorder/pipeline"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/shared/matchflow"
)

// The ERP smart-order autopilot.
//
// An order sent through POST /erp/v1/smart-orders used to stop at the column-
// mapping step and wait for a person. The owner's decision (2026-12-17) is that
// it completes on its own, exactly as a person clicking through would: the
// mapping is confirmed, the rows are matched, a supplier is chosen per line by
// the buyer's saved criteria, and the order is placed with the suppliers.
//
// What a person would have judged is decided conservatively, because nobody
// reviews it:
//
//   - A line is ordered only when its product is identified with confidence —
//     the matcher's own rule (accepted or confirmed: barcode, code, a saved
//     decision, an exact name, or a name match that passed every strength,
//     form and look-alike check). A name or AI match below
//     autopilotMinConfidence is left out even when the matcher accepted it.
//   - A line that changed between matching and placing (stock, coverage, a
//     catalogue edit) is re-checked once; if it still fails it is left out.
//   - A supplier's share that falls below that supplier's minimum order value
//     is left out rather than blocking every other supplier's share.
//
// Every line left out keeps its reason, and GET /erp/v1/smart-orders/{id}
// reports it, so the ERP can show the pharmacist what still needs ordering.
// Nothing is substituted: a line is ordered as matched or not at all.

// autopilotMinConfidence is the bar a name-similarity or AI match must clear
// to be ordered without a person. The matcher's own review cut-off is 0.85.
const autopilotMinConfidence = 0.90

// autopilotFinalizeAttempts bounds the place-refresh loop.
const autopilotFinalizeAttempts = 4

// autopilotTimeout bounds one automatic run end to end.
const autopilotTimeout = 25 * time.Minute

// Autopilot skip reasons, reported per line by the status endpoint.
const (
	autoSkipLowConfidence = "low_confidence_match"
	autoSkipVendorMinimum = "supplier_minimum_not_met"
	autoSkipVendorMaximum = "supplier_maximum_exceeded"
)

type smartOrderAutopilot struct {
	svc     *smartorder.Service
	repo    smartorder.Repository
	execute smartOrderExecutor
	fin     *smartorder.Finalizer
	log     *slog.Logger
}

// Begin confirms the mapping of a freshly drafted ERP run, stages its rows and
// queues it, then completes it in the background. It returns once the run is
// queued; an error leaves the run at the mapping step, where a person can
// still finish it from the website.
func (a *smartOrderAutopilot) Begin(ctx context.Context, run *smartorder.Run, userID int64) error {
	content, filename, err := a.svc.File(ctx, run.ID, run.OrganizationID)
	if err != nil {
		return fmt.Errorf("autopilot: read file: %w", err)
	}
	parsed, err := pipeline.Inspect(content, filename)
	if err != nil {
		return fmt.Errorf("autopilot: inspect: %w", err)
	}
	m := &smartorder.Mapping{HeaderRow: parsed.HeaderRow, Fields: erpCSVMapping(parsed.Headers)}
	if err := a.svc.ConfirmMapping(ctx, run, m); err != nil {
		return fmt.Errorf("autopilot: confirm mapping: %w", err)
	}
	lines, err := pipeline.Stage(content, filename, m, run.ID, run.OrganizationID)
	if err != nil {
		return fmt.Errorf("autopilot: stage: %w", err)
	}
	if len(lines) == 0 {
		return fmt.Errorf("autopilot: no rows staged")
	}
	if err := a.svc.StageLines(ctx, lines); err != nil {
		return fmt.Errorf("autopilot: save lines: %w", err)
	}
	if err := a.svc.Queue(ctx, run); err != nil {
		return fmt.Errorf("autopilot: queue: %w", err)
	}
	if err := a.svc.DropFile(ctx, run.ID, run.OrganizationID); err != nil {
		a.log.WarnContext(ctx, "autopilot: could not drop the file", "run_id", run.ID, "error", err)
	}

	runID, orgID := run.ID, run.OrganizationID
	go a.complete(runID, orgID, userID)
	return nil
}

// erpCSVMapping maps the columns of the CSV the drafter writes. The headers
// are our own, so the mapping is exact rather than guessed.
func erpCSVMapping(headers []string) map[int]string {
	fields := make(map[int]string, len(headers))
	for i, h := range headers {
		switch strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")) {
		case smartOrderHeaderName:
			fields[i] = "product_name"
		case smartOrderHeaderSKU:
			fields[i] = "sku"
		case smartOrderHeaderBarcode:
			fields[i] = "barcode"
		case smartOrderHeaderQuantity:
			fields[i] = "quantity"
		}
	}
	return fields
}

// complete runs the pipeline and places the order. It owns its context: the
// request that began the run has long been answered.
func (a *smartOrderAutopilot) complete(runID, orgID, userID int64) {
	ctx := database.WithTenant(context.Background(), orgID)
	ctx = authctx.ContextWithActor(ctx, authctx.Actor{
		UserID: userID, OrganizationID: orgID, OrgID: orgID, Role: "customer",
	})
	ctx, cancel := context.WithTimeout(ctx, autopilotTimeout)
	defer cancel()
	defer func() {
		if rec := recover(); rec != nil {
			a.log.Error("autopilot panicked", "run_id", runID, "panic", rec)
		}
	}()

	if err := a.execute(ctx, runID, orgID); err != nil {
		a.event(ctx, runID, orgID, "error", "تعذّرت معالجة الطلب الذكي تلقائياً.", "The smart order could not be processed automatically.")
		return
	}
	// The River worker, where deployed, may have claimed the run first; then
	// execute returned at once and the run is still being processed elsewhere.
	run, err := a.awaitRun(ctx, orgID, runID)
	if err != nil {
		a.log.ErrorContext(ctx, "autopilot: reload run", "run_id", runID, "error", err)
		return
	}
	if run.Status != smartorder.StatusCompleted {
		a.log.WarnContext(ctx, "autopilot: run did not complete", "run_id", runID, "status", run.Status)
		return
	}

	skipped := a.dropUncertain(ctx, run)
	orderID, err := a.place(ctx, run)
	switch {
	case err != nil:
		a.log.WarnContext(ctx, "autopilot: order not placed", "run_id", runID, "error", err)
		a.event(ctx, runID, orgID, "warn",
			"لم يُنشأ طلب تلقائياً: لا توجد أصناف مؤكدة المطابقة ومتاحة لدى مورد. راجع الطلب من سجل الطلبات الذكية.",
			"No order was placed automatically: no line was both confidently matched and available from a supplier.")
	default:
		a.log.InfoContext(ctx, "autopilot: order placed", "run_id", runID, "order_id", orderID, "skipped_low_confidence", skipped)
		a.event(ctx, runID, orgID, "info",
			"تم إنشاء الطلب تلقائياً رقم "+strconv.FormatInt(orderID, 10)+". الأصناف غير المؤكدة أو غير المتاحة لم تُطلب.",
			"Order "+strconv.FormatInt(orderID, 10)+" was placed automatically. Uncertain or unavailable lines were not ordered.")
	}
}

// awaitRun returns the run once it is no longer queued or processing.
func (a *smartOrderAutopilot) awaitRun(ctx context.Context, orgID, runID int64) (*smartorder.Run, error) {
	for {
		run, err := a.svc.GetByID(ctx, orgID, runID)
		if err != nil {
			return nil, err
		}
		if run.Status != smartorder.StatusQueued && run.Status != smartorder.StatusProcessing {
			return run, nil
		}
		select {
		case <-ctx.Done():
			return run, nil
		case <-time.After(3 * time.Second):
		}
	}
}

// dropUncertain removes ordered lines whose identification rests on a name or
// AI match below autopilotMinConfidence. A person's own correction, a saved
// decision, a code or barcode, and an exact name are never dropped here.
func (a *smartOrderAutopilot) dropUncertain(ctx context.Context, run *smartorder.Run) int {
	lines, _, err := a.svc.Results(ctx, run, smartorder.LineFilter{Outcome: string(smartorder.OutcomeOrdered), All: true})
	if err != nil {
		a.log.WarnContext(ctx, "autopilot: list lines", "run_id", run.ID, "error", err)
		return 0
	}
	n := 0
	for _, l := range lines {
		if !autopilotUncertain(l) {
			continue
		}
		if err := a.removeLine(ctx, l, autoSkipLowConfidence); err == nil {
			n++
		}
	}
	return n
}

// autopilotUncertain reports whether a line's match is too weak to order
// without a person.
func autopilotUncertain(l *smartorder.Line) bool {
	if l.CorrectedByUser || l.HumanLocked {
		return false
	}
	if l.MatchState == string(matchflow.StateConfirmed) {
		return false
	}
	switch matchflow.Basis(l.MatchBasis) {
	case matchflow.BasisIdentifier, matchflow.BasisKnowledgeHuman, matchflow.BasisKnowledgeCurated,
		matchflow.BasisKnowledgePlatform, matchflow.BasisExact, matchflow.BasisReviewer:
		return false
	case matchflow.BasisSimilarity, matchflow.BasisAI:
		return l.MatchConfidence < autopilotMinConfidence
	}
	switch l.MatchMethod {
	case smartorder.MethodBarcode, smartorder.MethodSKU, smartorder.MethodSavingProduct,
		smartorder.MethodLearnedMapping, smartorder.MethodExactName, smartorder.MethodManual:
		return false
	}
	return l.MatchConfidence < autopilotMinConfidence
}

// removeLine takes a line out of the order and records why on the line.
func (a *smartOrderAutopilot) removeLine(ctx context.Context, l *smartorder.Line, reason string) error {
	if err := a.svc.RemoveLine(ctx, l.OrganizationID, l.ID); err != nil {
		a.log.WarnContext(ctx, "autopilot: remove line", "line_id", l.ID, "error", err)
		return err
	}
	fresh, err := a.repo.GetLine(ctx, l.OrganizationID, l.ID)
	if err != nil {
		return nil
	}
	fresh.OutcomeReason = reason
	_ = a.repo.UpdateLines(ctx, []*smartorder.Line{fresh})
	return nil
}

// place finalizes the run, refreshing lines that changed and leaving out a
// supplier whose minimum or maximum order value the run cannot meet.
func (a *smartOrderAutopilot) place(ctx context.Context, run *smartorder.Run) (int64, error) {
	cfg, err := a.svc.Config(ctx, run.ID)
	if err == nil {
		if _, err := a.svc.Recalculate(ctx, run, cfg); err != nil {
			a.log.WarnContext(ctx, "autopilot: recalculate", "run_id", run.ID, "error", err)
		}
	}
	var lastErr error
	for attempt := 0; attempt < autopilotFinalizeAttempts; attempt++ {
		fresh, err := a.svc.GetByID(ctx, run.OrganizationID, run.ID)
		if err != nil {
			return 0, err
		}
		orderID, stale, err := a.fin.Finalize(ctx, fresh)
		if err == nil && len(stale) == 0 {
			return orderID, nil
		}
		if len(stale) > 0 {
			// Finalize already moved the changed lines out of "ordered"; a
			// refresh lets a line whose supplier merely changed come back.
			if rErr := a.svc.Refresh(ctx, fresh); rErr != nil {
				a.log.WarnContext(ctx, "autopilot: refresh", "run_id", run.ID, "error", rErr)
			}
			lastErr = fmt.Errorf("%d lines changed", len(stale))
			continue
		}
		lastErr = err
		if vendor, reason, ok := vendorLimitRefusal(err); ok {
			if a.dropVendor(ctx, fresh, vendor, reason) == 0 {
				return 0, err
			}
			continue
		}
		return 0, err
	}
	return 0, lastErr
}

// vendorLimitRefusal recognises checkout's per-supplier order value refusal.
func vendorLimitRefusal(err error) (int64, string, bool) {
	ae, ok := apperr.As(err)
	if !ok || ae == nil || ae.Fields == nil {
		return 0, "", false
	}
	var reason string
	switch ae.Code {
	case "checkout.vendor_min_not_met":
		reason = autoSkipVendorMinimum
	case "checkout.vendor_max_exceeded":
		reason = autoSkipVendorMaximum
	default:
		return 0, "", false
	}
	id, err := strconv.ParseInt(ae.Fields["vendor_org_id"], 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	return id, reason, true
}

// dropVendor removes every ordered line whose chosen offer is that supplier's.
func (a *smartOrderAutopilot) dropVendor(ctx context.Context, run *smartorder.Run, vendorOrgID int64, reason string) int {
	lines, _, err := a.svc.Results(ctx, run, smartorder.LineFilter{Outcome: string(smartorder.OutcomeOrdered), All: true})
	if err != nil {
		return 0
	}
	selections, err := a.repo.ListSelectionsByRun(ctx, run.OrganizationID, run.ID)
	if err != nil {
		return 0
	}
	n := 0
	for _, l := range lines {
		sel, ok := selections[l.ID]
		if !ok {
			continue
		}
		c, err := a.repo.GetCandidate(ctx, run.OrganizationID, sel.CandidateID)
		if err != nil || c == nil || c.VendorOrgID != vendorOrgID {
			continue
		}
		if a.removeLine(ctx, l, reason) == nil {
			n++
		}
	}
	return n
}

func (a *smartOrderAutopilot) event(ctx context.Context, runID, orgID int64, level, ar, en string) {
	if err := a.repo.AppendEvent(ctx, &smartorder.Event{
		RunID: runID, OrganizationID: orgID, Stage: smartorder.StageFinalize,
		Message: i18n.New(ar, en), Level: level,
	}); err != nil {
		a.log.WarnContext(ctx, "autopilot: event", "run_id", runID, "error", err)
	}
}
