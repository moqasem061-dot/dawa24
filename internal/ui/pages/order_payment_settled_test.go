package pages

import (
 "testing"
 "github.com/moqasem061-dot/dawa24/internal/modules/commerce"
)

func TestPaymentSettledRequiresActualPaidState(t *testing.T){
 for _,status:=range []commerce.PaymentStatus{commerce.PaymentUnpaid,commerce.PaymentAuthorized,commerce.PaymentPartiallyPaid,commerce.PaymentRefunded,commerce.PaymentPartiallyRefunded}{if IsPaymentSettled(status){t.Fatalf("%s labelled settled",status)}}
 if !IsPaymentSettled(commerce.PaymentPaid){t.Fatal("paid not settled")}
 if got:=FormatPaymentStatusLabel(commerce.PaymentUnpaid,"stryve","en",commerce.StatusDelivered);got==FormatPaymentStatusLabel(commerce.PaymentPaid,"stryve","en"){t.Fatal("unpaid Stryve labelled paid")}
}
