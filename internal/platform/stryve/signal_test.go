package stryve

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
	"time"
)

func signedSignal(key, idName string) url.Values {
	v := url.Values{"amount": {"123455"}, "paid": {"1"}, "supplier_reference": {"D24-test"}, "transaction_time": {"20230820144312"}, idName: {"remote-42"}}
	fields := []string{"paid", idName, "amount", "transaction_time", "supplier_reference"}
	v.Set("signed_field_names", strings.Join(fields, ","))
	signTestSignal(v, key)
	return v
}
func signTestSignal(v url.Values, key string) {
	var pairs []string
	for _, f := range strings.Split(v.Get("signed_field_names"), ",") {
		pairs = append(pairs, f+"="+v.Get(f))
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(strings.Join(pairs, ",")))
	v.Set("signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}
func TestVerifySignalRequiredFieldsOrderAndKeys(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"stryve_reference", "stryve_invoice_id"} {
		v := signedSignal("secret", id)
		encoded, err := url.ParseQuery(v.Encode())
		if err != nil {
			t.Fatal(err)
		}
		if err := VerifySignal([]SignalKey{{Secret: "secret"}}, encoded, now); err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"amount", "paid", "supplier_reference", "transaction_time", id} {
			weak, _ := url.ParseQuery(v.Encode())
			names := strings.Split(weak.Get("signed_field_names"), ",")
			var keep []string
			for _, n := range names {
				if n != field {
					keep = append(keep, n)
				}
			}
			weak.Set("signed_field_names", strings.Join(keep, ","))
			signTestSignal(weak, "secret")
			if err := VerifySignal([]SignalKey{{Secret: "secret"}}, weak, now); err != ErrWeakSignalFields {
				t.Fatalf("missing %s: %v", field, err)
			}
		}
		v.Set("amount", "1")
		if VerifySignal([]SignalKey{{Secret: "secret"}}, v, now) == nil {
			t.Fatal("tamper accepted")
		}
	}
	v := signedSignal("old", "stryve_invoice_id")
	expires := now.Add(time.Hour)
	if err := VerifySignal([]SignalKey{{Secret: "new"}, {Secret: "old", ValidUntil: &expires}}, v, now); err != nil {
		t.Fatal(err)
	}
	if VerifySignal([]SignalKey{{Secret: "old", ValidUntil: &expires}}, v, expires) == nil {
		t.Fatal("expired key accepted")
	}
	v.Add("amount", "123455")
	if VerifySignal([]SignalKey{{Secret: "old"}}, v, now) == nil {
		t.Fatal("duplicate value accepted")
	}
}
