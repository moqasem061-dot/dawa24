package stryve_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

func TestCreateBodyTimeoutIsUncertainOutcome(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"success":`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	client, err := stryve.New(stryve.Config{BaseURL: srv.URL, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.CreateInvoice(context.Background(), stryve.Credentials{AccessToken: "token"}, stryve.CreateInvoiceRequest{SupplierReference: "D24-1-ABCDEFGH", Amount: money.FromMinor(10), ReturnURL: "https://example.test/return"})
	var failure *stryve.Error
	if !errors.As(err, &failure) || !failure.TimedOut {
		t.Fatalf("body timeout not recorded as uncertain: %v", err)
	}
}
