package stryve

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// Field is one signed request field, in the order it is listed in
// signed_field_names.
type Field struct {
	Name  string
	Value string
}

// Sign returns base64(HMAC-SHA256(key, "name1=value1,name2=value2,...")) with
// the fields in signed_field_names order. The key is the supplier's "Secret Key"
// (Stryve's third credential, after Client ID and Client Secret).
//
// Stryve confirmed this format and published a test vector, pinned in
// signer_test.go. This is the one place the signed-string format lives.
func Sign(key []byte, fields []Field) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		parts[i] = f.Name + "=" + f.Value
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(strings.Join(parts, ",")))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// SignedFieldNames is the value of the signed_field_names request field.
func SignedFieldNames(fields []Field) string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.Name
	}
	return strings.Join(names, ",")
}
