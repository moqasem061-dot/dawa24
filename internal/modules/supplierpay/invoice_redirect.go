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

func adoptInvoice(invoice Invoice, res stryve.StatusResult, hosts []string) (stryve.CreateInvoiceResult, error) {
	if invoice.CreateTimedOutAt == nil || res.InvoiceID == "" || res.SupplierReference == "" || res.SupplierReference != invoice.SupplierReference || res.RedirectURL == "" || (res.Status != stryve.StatusPending && res.Status != stryve.StatusPaid) {
		return stryve.CreateInvoiceResult{}, ErrUnsafeAdoption
	}
	redirect, err := ValidatePayURL(res.RedirectURL, hosts)
	if err != nil {
		return stryve.CreateInvoiceResult{}, ErrUnsafeAdoption
	}
	return stryve.CreateInvoiceResult{InvoiceID: res.InvoiceID, RedirectURL: redirect}, nil
}
