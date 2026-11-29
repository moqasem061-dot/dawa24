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

// signedSignal builds a signal exactly as Stryve's supplier-integration docs
// describe it: amounts in EGP with decimals, the documented field list.
func signedSignal(key string, kind SignalKind) url.Values {
	v := url.Values{"amount": {"1234.55"}, "paid": {"1"}, "supplier_reference": {"D24-test"}, "transaction_time": {"20261121120500"}}
	fields := CallbackSignedFields
	if kind == SignalReturn {
		v.Set("stryve_invoice_id", "remote-42")
		fields = ReturnSignedFields
	}
	v.Set("signed_field_names", fields)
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

func TestVerifySignalDocumentedFieldLists(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	keys := []SignalKey{{Secret: "secret"}}
	for _, kind := range []SignalKind{SignalReturn, SignalCallback} {
		v := signedSignal("secret", kind)
		encoded, err := url.ParseQuery(v.Encode()) // commas and base64 decoded once
		if err != nil {
			t.Fatal(err)
		}
		if err := VerifySignal(kind, keys, encoded, now); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		// Any other list, even a superset or a reordering, is refused.
		for _, list := range []string{
			"paid", "amount,paid,supplier_reference", "transaction_time,amount,paid,supplier_reference",
			v.Get("signed_field_names") + ",message",
		} {
			weak, _ := url.ParseQuery(v.Encode())
			weak.Set("signed_field_names", list)
			signTestSignal(weak, "secret")
			if err := VerifySignal(kind, keys, weak, now); err != ErrWeakSignalFields {
				t.Fatalf("%s list %q: %v", kind, list, err)
			}
		}
		tampered, _ := url.ParseQuery(v.Encode())
		tampered.Set("amount", "1.00")
		if VerifySignal(kind, keys, tampered, now) == nil {
			t.Fatalf("%s: tamper accepted", kind)
		}
	}
	// A callback list on a return (no invoice id) is refused, and vice versa.
	if VerifySignal(SignalReturn, keys, signedSignal("secret", SignalCallback), now) != ErrWeakSignalFields {
		t.Fatal("callback list accepted as a return")
	}
	if VerifySignal(SignalCallback, keys, signedSignal("secret", SignalReturn), now) != ErrWeakSignalFields {
		t.Fatal("return list accepted as a callback")
	}
	if VerifySignal("other", keys, signedSignal("secret", SignalCallback), now) != ErrWeakSignalFields {
		t.Fatal("unknown kind accepted")
	}
}

func TestVerifySignalKeysAndDuplicates(t *testing.T) {
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	v := signedSignal("old", SignalReturn)
	expires := now.Add(time.Hour)
	if err := VerifySignal(SignalReturn, []SignalKey{{Secret: "new"}, {Secret: "old", ValidUntil: &expires}}, v, now); err != nil {
		t.Fatal(err)
	}
	if VerifySignal(SignalReturn, []SignalKey{{Secret: "old", ValidUntil: &expires}}, v, expires) == nil {
		t.Fatal("expired key accepted")
	}
	v.Add("amount", "1234.55")
	if VerifySignal(SignalReturn, []SignalKey{{Secret: "old"}}, v, now) == nil {
		t.Fatal("duplicate value accepted")
	}
}
