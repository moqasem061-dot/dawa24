package queue

import "github.com/riverqueue/river"

type SupplierPayCreateInvoiceArgs struct {
	InvoiceID        int64  `json:"invoice_id" river:"unique"`
	SupplierOrgID    int64  `json:"supplier_org_id"`
	ReturnTokenKeyID string `json:"return_token_key_id"`
	ReturnTokenEnc   []byte `json:"return_token_enc"`
}

func (SupplierPayCreateInvoiceArgs) Kind() string { return "supplierpay.create_invoice" }
func (SupplierPayCreateInvoiceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "maintenance", MaxAttempts: 100, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

type SupplierPayRecheckArgs struct{}

type SupplierPayCheckInvoiceArgs struct {
	InvoiceID     int64 `json:"invoice_id" river:"unique"`
	SupplierOrgID int64 `json:"supplier_org_id"`
}

func (SupplierPayCheckInvoiceArgs) Kind() string { return "supplierpay.check_invoice" }

type SupplierPayCancelInvoiceArgs struct {
	InvoiceID     int64  `json:"invoice_id" river:"unique"`
	SupplierOrgID int64  `json:"supplier_org_id"`
	ActorUserID   int64  `json:"actor_user_id"`
	Reason        string `json:"reason"`
	Source        string `json:"source"`
}

func (SupplierPayCancelInvoiceArgs) Kind() string { return "supplierpay.cancel_invoice" }
func (SupplierPayCancelInvoiceArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "maintenance", MaxAttempts: 100, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

func (SupplierPayRecheckArgs) Kind() string { return "supplierpay.recheck" }
func (SupplierPayRecheckArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: "maintenance", MaxAttempts: 1}
}
