package stryve

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"time"
)

var ErrWeakSignalFields = errors.New("stryve: incomplete signed fields")
var ErrBadSignal = errors.New("stryve: invalid signal signature")

// SignalKey may verify a retired key only until its replacement grace expires.
type SignalKey struct {
	Secret     string
	ValidUntil *time.Time
}

func (SignalKey) String() string   { return "[redacted]" }
func (SignalKey) GoString() string { return "[redacted]" }

// Signed field lists from Stryve's supplier-integration docs. A signal must use
// exactly the list for its kind, in this order; anything else is rejected so a
// sender cannot sign fewer fields.
const (
	ReturnSignedFields   = "amount,paid,supplier_reference,stryve_invoice_id,transaction_time"
	CallbackSignedFields = "amount,paid,supplier_reference,transaction_time"
)

// SignalKind selects the expected signed field list.
type SignalKind string

const (
	SignalReturn   SignalKind = "return"
	SignalCallback SignalKind = "callback"
)

// VerifySignal consumes already decoded form/query values. Decoding again would
// accept different bytes from the values subsequently bound to the invoice.
func VerifySignal(kind SignalKind, keys []SignalKey, values url.Values, now time.Time) error {
	if len(values["signed_field_names"]) != 1 || len(values["signature"]) != 1 {
		return ErrBadSignal
	}
	expected := CallbackSignedFields
	if kind == SignalReturn {
		expected = ReturnSignedFields
	} else if kind != SignalCallback {
		return ErrWeakSignalFields
	}
	if values.Get("signed_field_names") != expected {
		return ErrWeakSignalFields
	}
	names := strings.Split(expected, ",")
	pairs := make([]string, 0, len(names))
	for _, name := range names {
		if len(values[name]) != 1 || len(values.Get(name)) > 4096 {
			return ErrBadSignal
		}
		pairs = append(pairs, name+"="+values.Get(name))
	}
	signature, err := base64.StdEncoding.DecodeString(values.Get("signature"))
	if err != nil || len(signature) != sha256.Size {
		return ErrBadSignal
	}
	data := []byte(strings.Join(pairs, ","))
	valid := false
	for _, key := range keys {
		if key.Secret == "" || key.ValidUntil != nil && !now.Before(*key.ValidUntil) {
			continue
		}
		mac := hmac.New(sha256.New, []byte(key.Secret))
		_, _ = mac.Write(data)
		if hmac.Equal(signature, mac.Sum(nil)) {
			valid = true
		}
	}
	if !valid {
		return ErrBadSignal
	}
	return nil
}
