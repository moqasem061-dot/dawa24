package http

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
)

// smartOrderBody is the body of POST /smart-orders. Item fields stay raw so a
// fractional or string quantity, or an object where a text is expected, is judged
// here and named in the error, never silently coerced.
type smartOrderBody struct {
	Reference string               `json:"reference"`
	Name      string               `json:"name"`
	Items     []smartOrderItemBody `json:"items"`
}

type smartOrderItemBody struct {
	ProductName json.RawMessage `json:"productName"`
	Barcode     json.RawMessage `json:"barcode"`
	SKU         json.RawMessage `json:"sku"`
	Quantity    json.RawMessage `json:"quantity"`
}

// request turns the body into the service request. A quantity that is not a whole
// JSON number becomes 0, which the service refuses as ERP_SMART_ORDER_ITEM_INVALID
// with the item number. A text field that is neither a string nor a number is
// refused here with the same code.
func (b smartOrderBody) request() (erp.CreateSmartOrderRequest, *erp.Error) {
	req := erp.CreateSmartOrderRequest{Reference: b.Reference, Name: b.Name}
	for i, item := range b.Items {
		out := erp.SmartOrderItem{}
		var bad []string
		for _, f := range []struct {
			name string
			raw  json.RawMessage
			dst  *string
		}{{"productName", item.ProductName, &out.ProductName}, {"barcode", item.Barcode, &out.Barcode}, {"sku", item.SKU, &out.SKU}} {
			text, ok := optionalScalar(f.raw)
			if !ok {
				bad = append(bad, f.name)
			}
			*f.dst = text
		}
		if len(bad) > 0 {
			return erp.CreateSmartOrderRequest{}, erp.NewError("ERP_SMART_ORDER_ITEM_INVALID", 422, map[string]any{"item": i + 1, "fields": bad})
		}
		qty, err := strconv.Atoi(strings.TrimSpace(string(item.Quantity)))
		if err != nil {
			qty = 0
		}
		out.Quantity = qty
		req.Items = append(req.Items, out)
	}
	return req, nil
}

// optionalScalar reads an optional JSON string or number as text. A missing or
// null value is "" and valid; an object, array or boolean is not.
func optionalScalar(raw json.RawMessage) (string, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return "", true
	}
	return scalarText(raw)
}

// postSmartOrder parks a smart-order draft at the mapping step: 201 for a new
// draft, 200 for a reference the caller already sent.
func (h *Handler) postSmartOrder(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, r, erp.NewError("ERP_AUTH_MISSING", 401, nil))
		return
	}
	raw, err := readBody(w, r)
	if err != nil {
		return // readBody already wrote the envelope
	}
	var body smartOrderBody
	if err := json.Unmarshal(raw, &body); err != nil {
		writeError(w, r, erp.NewError("ERP_BAD_JSON", 400, map[string]any{"position": 0}))
		return
	}
	req, bad := body.request()
	setCallRef(r.Context(), strings.TrimSpace(body.Reference))
	if bad != nil {
		writeError(w, r, bad)
		return
	}
	res, err := h.svc.CreateSmartOrder(r.Context(), principal, req)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusCreated
	if res.Replay {
		status = http.StatusOK
	}
	writeOK(w, r, status, res.Row)
}

// getSmartOrder answers GET /smart-orders/{smartOrderId}: the run's state, the
// order it placed, and every line ordered or skipped with its reason.
func (h *Handler) getSmartOrder(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, r, erp.NewError("ERP_AUTH_MISSING", 401, nil))
		return
	}
	id := chi.URLParam(r, "smartOrderId")
	setCallRef(r.Context(), id)
	st, err := h.svc.GetSmartOrder(r.Context(), principal, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeOK(w, r, http.StatusOK, st)
}
