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

// VerifySignal consumes already decoded form/query values. Decoding again would
// accept different bytes from the values subsequently bound to the invoice.
func VerifySignal(keys []SignalKey, values url.Values, now time.Time) error {
	if len(values["signed_field_names"]) != 1 || len(values["signature"]) != 1 {
		return ErrBadSignal
	}
	names := strings.Split(values.Get("signed_field_names"), ",")
	if len(names) > 32 {
		return ErrWeakSignalFields
	}
	seen := map[string]bool{}
	pairs := make([]string, 0, len(names))
	for _, name := range names {
		if name == "" || len(name) > 64 || name == "signature" || name == "signed_field_names" || seen[name] {
			return ErrWeakSignalFields
		}
		for _, ch := range name {
			if !(ch >= 'a' && ch <= 'z' || ch == '_') {
				return ErrWeakSignalFields
			}
		}
		if len(values[name]) != 1 || len(values.Get(name)) > 4096 {
			return ErrBadSignal
		}
		seen[name] = true
		pairs = append(pairs, name+"="+values.Get(name))
	}
	for _, required := range []string{"amount", "paid", "supplier_reference", "transaction_time"} {
		if !seen[required] {
			return ErrWeakSignalFields
		}
	}
	if !seen["stryve_reference"] && !seen["stryve_invoice_id"] {
		return ErrWeakSignalFields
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
