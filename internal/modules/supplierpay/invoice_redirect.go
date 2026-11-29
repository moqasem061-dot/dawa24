package supplierpay

import (
	"errors"
	"net/url"
	"strings"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

var ErrUnsafePayURL = errors.New("supplierpay: unsafe payment redirect")
var ErrUnsafeAdoption = errors.New("supplierpay: invoice adoption could not be verified")

func ValidatePayURL(raw string, hosts []string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return "", ErrUnsafePayURL
	}
	for _, host := range hosts {
		if strings.EqualFold(u.Host, host) {
			return u.String(), nil
		}
	}
	return "", ErrUnsafePayURL
}

// adoptInvoice accepts the Stryve invoice found by our own unique
// supplier_reference after an uncertain create. Stryve's check-status answer
// carries no reference or redirect URL (supplier-integration docs), so the
// lookup key itself binds it to this invoice; it must also report a documented
// status and, when present, exactly our amount.
func adoptInvoice(invoice Invoice, res stryve.StatusResult) (string, error) {
	if invoice.CreateTimedOutAt == nil && invoice.CreateAttempts == 0 {
		return "", ErrUnsafeAdoption
	}
	if res.InvoiceID == "" || !res.Status.Known() || res.HasAmount && res.Amount.Minor() != invoice.Amount.Minor() {
		return "", ErrUnsafeAdoption
	}
	if res.SupplierReference != "" && res.SupplierReference != invoice.SupplierReference {
		return "", ErrUnsafeAdoption
	}
	return res.InvoiceID, nil
}
