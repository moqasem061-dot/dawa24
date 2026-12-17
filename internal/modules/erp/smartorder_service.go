package erp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// smartOrderAuditAction names the audit row written when a draft is created.
const smartOrderAuditAction = "erp.smartorder.create"

// Field limits of one smart-order item and of the request.
const (
	maxSmartOrderQuantity = 100000
	maxSmartOrderName     = 120
	maxItemProductName    = 300
	maxItemBarcode        = 64
	maxItemSKU            = 100
)

// CreateSmartOrder creates a smart order for the buyer organization of the key.
// The drafter hands it to the autopilot, which completes it in the background
// (matching, supplier choice, placing the order); GetSmartOrder reads the result. A retry with
// the same reference and body returns the stored draft (Replay) and never a
// second one; the same reference with another body is ERP_IDEMPOTENCY_CONFLICT.
// A refusal deletes the idempotency row so the caller can retry. A crash leaves
// the row in progress; after the stale window the reference is taken again (the
// earlier draft, if it was written, stays in the buyer's history as a draft).
func (s *Service) CreateSmartOrder(ctx context.Context, p Principal, req CreateSmartOrderRequest) (SmartOrderResult, error) {
	if err := requireScope(p, ScopeSmartOrderWrite); err != nil {
		return SmartOrderResult{}, err
	}
	req, err := normalizeSmartOrder(req)
	if err != nil {
		return SmartOrderResult{}, err
	}
	if p.BuyingUserID == nil || p.BranchID <= 0 {
		return SmartOrderResult{}, smartOrderNotAllowed("buying_user_or_branch")
	}
	active, err := s.repo.ActiveMember(ctx, p.OrganizationID, *p.BuyingUserID)
	if err != nil {
		return SmartOrderResult{}, NewError("ERP_INTERNAL", 500, nil)
	}
	if !active {
		return SmartOrderResult{}, smartOrderNotAllowed("buying_user_inactive")
	}
	if s.ports.SmartOrders == nil {
		return SmartOrderResult{}, NewError("ERP_UNAVAILABLE", 503, nil)
	}

	ref := req.Reference
	sha := smartOrderDigest(req)
	state, err := s.repo.BeginSmartOrder(ctx, p.OrganizationID, p.IntegrationID, ref, sha)
	if err != nil {
		return SmartOrderResult{}, NewError("ERP_INTERNAL", 500, nil)
	}
	if !state.Created {
		if state.RequestSHA != sha {
			return SmartOrderResult{}, NewError("ERP_IDEMPOTENCY_CONFLICT", 409, nil)
		}
		if state.Replay {
			return replaySmartOrder(state.Response)
		}
		if !state.Stale {
			return SmartOrderResult{}, NewError("ERP_SMART_ORDER_IN_PROGRESS", 409, nil)
		}
		if err := s.repo.DeleteSmartOrder(ctx, p.OrganizationID, p.IntegrationID, ref); err != nil {
			return SmartOrderResult{}, NewError("ERP_INTERNAL", 500, nil)
		}
		state, err = s.repo.BeginSmartOrder(ctx, p.OrganizationID, p.IntegrationID, ref, sha)
		if err != nil || !state.Created {
			return SmartOrderResult{}, NewError("ERP_SMART_ORDER_IN_PROGRESS", 409, nil)
		}
	}

	draft, err := s.ports.SmartOrders.Draft(ctx, SmartOrderDraftRequest{
		OrganizationID: p.OrganizationID, UserID: *p.BuyingUserID, BranchID: p.BranchID,
		Name: req.Name, Items: req.Items,
	})
	if err != nil {
		// Nothing was stored, so the reference is free for a retry either way.
		_ = s.repo.DeleteSmartOrder(ctx, p.OrganizationID, p.IntegrationID, ref)
		var e *Error
		if !errors.As(err, &e) {
			return SmartOrderResult{}, NewError("ERP_INTERNAL", 500, nil)
		}
		return SmartOrderResult{}, e
	}
	row := SmartOrderRow{
		SmartOrderID: draft.PublicID, RunNumber: draft.RunNumber, State: draft.State, Step: draft.Step,
		ItemCount: len(req.Items), ContinueURL: s.smartOrderContinueURL(draft.PublicID, draft.Step), CreatedAt: draft.CreatedAt.UTC(),
	}
	body, err := json.Marshal(row)
	if err != nil {
		return SmartOrderResult{}, NewError("ERP_INTERNAL", 500, nil)
	}
	keyID := p.KeyID
	audit := AuditRecord{Action: smartOrderAuditAction, EntityType: "smart_order", EntityID: draft.PublicID,
		After: map[string]any{"runNumber": draft.RunNumber, "reference": ref, "itemCount": len(req.Items)}, ActorKeyID: &keyID, ActorKind: "api_key"}
	if err := s.repo.FinishSmartOrder(ctx, p.OrganizationID, p.IntegrationID, ref, draft.RunNumber, body, audit); err != nil {
		return SmartOrderResult{}, NewError("ERP_INTERNAL", 500, nil)
	}
	return SmartOrderResult{Row: row}, nil
}

// smartOrderNotAllowed is the 403 for a key that cannot run smart orders. reason
// names the cause: buying_user_or_branch, buying_user_inactive, or (from the
// adapter) branch_unusable and organization.
func smartOrderNotAllowed(reason string) *Error {
	return NewError("ERP_SMART_ORDER_NOT_ALLOWED", 403, map[string]any{"reason": reason})
}

// normalizeSmartOrder trims every text field and judges the request in the order
// reference, name, item count, then each item. Nothing is written here.
func normalizeSmartOrder(req CreateSmartOrderRequest) (CreateSmartOrderRequest, error) {
	req.Reference = strings.TrimSpace(req.Reference)
	req.Name = strings.TrimSpace(req.Name)
	if req.Reference == "" || len(req.Reference) > maxExternalReference {
		return req, NewError("ERP_VALIDATION", 422, map[string]any{"fields": []string{"reference"}})
	}
	if len([]rune(req.Name)) > maxSmartOrderName {
		return req, NewError("ERP_VALIDATION", 422, map[string]any{"fields": []string{"name"}})
	}
	if len(req.Items) == 0 {
		return req, NewError("ERP_SMART_ORDER_EMPTY", 422, nil)
	}
	if len(req.Items) > SmartOrderItemsMax {
		return req, NewError("ERP_SMART_ORDER_TOO_MANY", 422, map[string]any{"limit": SmartOrderItemsMax})
	}
	items := make([]SmartOrderItem, len(req.Items))
	for i, it := range req.Items {
		it.ProductName, it.Barcode, it.SKU = strings.TrimSpace(it.ProductName), strings.TrimSpace(it.Barcode), strings.TrimSpace(it.SKU)
		var bad []string
		if it.ProductName == "" && it.Barcode == "" && it.SKU == "" {
			bad = append(bad, "productName", "barcode", "sku")
		}
		if len([]rune(it.ProductName)) > maxItemProductName {
			bad = append(bad, "productName")
		}
		if len(it.Barcode) > maxItemBarcode {
			bad = append(bad, "barcode")
		}
		if len(it.SKU) > maxItemSKU {
			bad = append(bad, "sku")
		}
		if it.Quantity < 1 || it.Quantity > maxSmartOrderQuantity {
			bad = append(bad, "quantity")
		}
		if len(bad) > 0 {
			return req, NewError("ERP_SMART_ORDER_ITEM_INVALID", 422, map[string]any{"item": i + 1, "fields": bad})
		}
		items[i] = it
	}
	req.Items = items
	return req, nil
}

// smartOrderContinueURL is the dashboard link that resumes the draft at the
// mapping step.
// A run the autopilot took (step past mapping) opens on its progress page, which
// moves on to the results or the placed order by itself.
func (s *Service) smartOrderContinueURL(publicID string, step int) string {
	page := "/mapping"
	if step > 2 {
		page = "/progress"
	}
	return strings.TrimRight(s.cfg.BaseURL, "/") + "/customer/smart-order/" + publicID + page
}

// replaySmartOrder returns the stored draft of an earlier call with the same reference.
func replaySmartOrder(stored []byte) (SmartOrderResult, error) {
	var row SmartOrderRow
	if err := json.Unmarshal(stored, &row); err != nil {
		return SmartOrderResult{}, NewError("ERP_INTERNAL", 500, nil)
	}
	return SmartOrderResult{Replay: true, Row: row}, nil
}

// smartOrderDigest fingerprints the normalized request.
func smartOrderDigest(req CreateSmartOrderRequest) string {
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
