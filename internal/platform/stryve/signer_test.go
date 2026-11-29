package stryve

import (
	"strings"
	"testing"
)

// Vectors computed independently (Python hmac/hashlib, base64) so the Go signer
// is checked against another implementation, not against itself.
func TestSignVectors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		key    string
		fields []Field
		want   string
	}{
		// Stryve's official test vector (confirmed by Stryve): key is the
		// supplier's "Secret Key", data is name=value pairs joined by commas in
		// signed_field_names order.
		{"stryve official vector", "eBku994pzjcHaLCqpmvnneDMxDf3LdBi", []Field{
			{"supplier_reference", "TEST123"}, {"amount", "150000"}, {"transaction_time", "20230820144312"},
		}, "obBnn2lRDvRvtdBkOLvtjHMK1dEb1riThYponQU6pWY="},
		{"create", "test-signing-key", []Field{
			{"supplier_reference", "D24-1-ABCDEFGH"}, {"amount", "10.00"}, {"transaction_time", "20261129120000"},
		}, "yrEqtPKhQdiQ0cUglA067Q2YeHaOxPCjYv5ZXt9GTyc="},
		{"check status", "test-signing-key", []Field{
			{"invoice_id", "inv_123"}, {"timestamp", "20261129120500"},
		}, "/RBPudzdOJ/pHfC6MbIY3pgHbxMfElzC+zhw9PXVGCs="},
		{"single field", "k", []Field{{"a", "1"}}, "MQ9X3kmHNWO4VZmkqqaIiDxcbrx9OSUCDZk3nRpNCvg="},
		{"small amount", "test-signing-key", []Field{
			{"supplier_reference", "D24-1-ABCDEFGH"}, {"amount", "0.10"}, {"transaction_time", "20261129120000"},
		}, "yvr0U9ghlXTZ4+/BBRfIt+0+j2zmh3yGK3YwQfelLaU="},
		{"non ascii key", "ключ", []Field{{"amount", "1234.55"}}, "puPB6tavUaxrqlNGb542hwIRDP806PlcFGMmJRWWQno="},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Sign([]byte(tc.key), tc.fields); got != tc.want {
				t.Errorf("Sign = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSignOrderMatters(t *testing.T) {
	a := Sign([]byte("k"), []Field{{"x", "1"}, {"y", "2"}})
	b := Sign([]byte("k"), []Field{{"y", "2"}, {"x", "1"}})
	if a == b {
		t.Fatal("field order must change the signature")
	}
}

func TestSignedFieldNames(t *testing.T) {
	got := SignedFieldNames([]Field{{"supplier_reference", "x"}, {"amount", "1"}, {"transaction_time", "t"}})
	if got != "supplier_reference,amount,transaction_time" {
		t.Fatalf("SignedFieldNames = %q", got)
	}
}

func TestSignDoesNotMutateOrLeak(t *testing.T) {
	key := []byte("super-secret-key")
	sig := Sign(key, []Field{{"a", "b"}})
	if strings.Contains(sig, "super-secret-key") {
		t.Fatal("signature contains the key")
	}
	if string(key) != "super-secret-key" {
		t.Fatal("key was modified")
	}
}
