package stryve_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

func TestStatusPreservesOptionalAdoptionFields(t *testing.T) {
	for _, extra := range []string{"", `,"supplier_reference":"D24-1-ABCDEFGH","redirect_url":"https://pay.example/1"`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"success":true,"invoice_id":"remote-1","status":"pending"`+extra+`}`)
		}))
		cli, err := stryve.New(stryve.Config{BaseURL: srv.URL})
		if err != nil {
			t.Fatal(err)
		}
		res, err := cli.CheckStatus(context.Background(), stryve.Credentials{AccessToken: "test-token"}, stryve.InvoiceRef{InvoiceID: "remote-1"})
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if extra != "" && (res.SupplierReference != "D24-1-ABCDEFGH" || res.RedirectURL != "https://pay.example/1") {
			t.Fatalf("optional fields lost: %+v", res)
		}
		if extra == "" && (res.SupplierReference != "" || res.RedirectURL != "") {
			t.Fatal("invented missing adoption fields")
		}
	}
}
