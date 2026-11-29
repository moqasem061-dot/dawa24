package main

import (
	"bytes"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"testing"
)

func TestRotateCredentialRowPreservesValuesAndAAD(t *testing.T) {
	keys := map[string][]byte{"old": bytes.Repeat([]byte{1}, 32), "new": bytes.Repeat([]byte{2}, 32)}
	old, _ := secretbox.New(keys, "old")
	current, _ := secretbox.New(keys, "new")
	row := rotationRow{ID: 1, OrgID: 42, Version: 3, KeyID: "old"}
	values := map[string]string{supplierpay.ColClientID: "client-canary", supplierpay.ColClientSecret: "secret-canary", supplierpay.ColSigningKey: "signing-canary", supplierpay.ColToken: "token-canary"}
	for _, field := range []struct {
		column string
		value  *[]byte
	}{{supplierpay.ColClientID, &row.ClientID}, {supplierpay.ColClientSecret, &row.ClientSecret}, {supplierpay.ColSigningKey, &row.SigningKey}, {supplierpay.ColToken, &row.Token}} {
		_, ct, err := old.Encrypt([]byte(values[field.column]), supplierpay.CredentialAAD(row.OrgID, field.column, row.Version))
		if err != nil {
			t.Fatal(err)
		}
		*field.value = ct
	}
	tokenKey := "old"
	row.TokenKeyID = &tokenKey
	result, changed, err := rotateCredentialRow(current, row)
	if err != nil || !changed || result.KeyID != "new" || *result.TokenKeyID != "new" {
		t.Fatalf("rotation changed=%v err=%v", changed, err)
	}
	for _, field := range []struct {
		column string
		value  []byte
	}{{supplierpay.ColClientID, result.ClientID}, {supplierpay.ColClientSecret, result.ClientSecret}, {supplierpay.ColSigningKey, result.SigningKey}, {supplierpay.ColToken, result.Token}} {
		plain, err := current.Decrypt("new", field.value, supplierpay.CredentialAAD(row.OrgID, field.column, row.Version))
		if err != nil || string(plain) != values[field.column] {
			t.Fatalf("%s value changed", field.column)
		}
		if _, err := current.Decrypt("new", field.value, supplierpay.CredentialAAD(43, field.column, row.Version)); err == nil {
			t.Fatal("AAD lost")
		}
	}
	if _, changed, err := rotateCredentialRow(current, result); err != nil || changed {
		t.Fatal("rotation not idempotent")
	}
	row.OrgID = 43
	if _, _, err := rotateCredentialRow(current, row); err == nil {
		t.Fatal("foreign ciphertext accepted")
	}
}
