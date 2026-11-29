package secretbox

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func key(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func newBox(t *testing.T) *Box {
	t.Helper()
	b, err := New(map[string][]byte{"v1": key(t), "v2": key(t)}, "v1")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRoundTrip(t *testing.T) {
	b := newBox(t)
	aad := []byte("supplierpay.connection:7:client_secret:1")
	id, ct, err := b.Encrypt([]byte("canary-secret"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if id != "v1" {
		t.Fatalf("key id = %q, want v1", id)
	}
	if bytes.Contains(ct, []byte("canary-secret")) {
		t.Fatal("ciphertext contains the plaintext")
	}
	got, err := b.Decrypt(id, ct, aad)
	if err != nil || string(got) != "canary-secret" {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
}

func TestWrongAADFails(t *testing.T) {
	b := newBox(t)
	id, ct, _ := b.Encrypt([]byte("x"), []byte("supplierpay.connection:7:client_secret:1"))
	for _, aad := range []string{
		"supplierpay.connection:8:client_secret:1", // another organization
		"supplierpay.connection:7:signing_key:1",   // another field
		"supplierpay.connection:7:client_secret:2", // another version
		"",
	} {
		if _, err := b.Decrypt(id, ct, []byte(aad)); !errors.Is(err, ErrDecrypt) {
			t.Errorf("aad %q: err = %v, want ErrDecrypt", aad, err)
		}
	}
}

func TestTamperedCiphertextFails(t *testing.T) {
	b := newBox(t)
	aad := []byte("a")
	id, ct, _ := b.Encrypt([]byte("hello"), aad)
	for i := range ct {
		bad := append([]byte(nil), ct...)
		bad[i] ^= 0x01
		if _, err := b.Decrypt(id, bad, aad); !errors.Is(err, ErrDecrypt) {
			t.Fatalf("flip byte %d: err = %v, want ErrDecrypt", i, err)
		}
	}
	if _, err := b.Decrypt(id, ct[:5], aad); !errors.Is(err, ErrDecrypt) {
		t.Errorf("truncated: err = %v", err)
	}
	if _, err := b.Decrypt(id, nil, aad); !errors.Is(err, ErrDecrypt) {
		t.Errorf("empty: err = %v", err)
	}
}

func TestUnknownKeyIDFails(t *testing.T) {
	b := newBox(t)
	_, ct, _ := b.Encrypt([]byte("x"), nil)
	if _, err := b.Decrypt("v9", ct, nil); !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("err = %v, want ErrUnknownKey", err)
	}
}

func TestWrongKeyFails(t *testing.T) {
	b := newBox(t)
	id, ct, _ := b.Encrypt([]byte("x"), nil)
	other := newBox(t)
	if _, err := other.Decrypt(id, ct, nil); !errors.Is(err, ErrDecrypt) {
		t.Fatalf("err = %v, want ErrDecrypt", err)
	}
}

func TestNonceUniqueness(t *testing.T) {
	b := newBox(t)
	seen := make(map[string]struct{}, 10000)
	for i := 0; i < 10000; i++ {
		_, ct, err := b.Encrypt([]byte("same"), []byte("same"))
		if err != nil {
			t.Fatal(err)
		}
		n := string(ct[:12])
		if _, dup := seen[n]; dup {
			t.Fatalf("nonce repeated at encryption %d", i)
		}
		seen[n] = struct{}{}
	}
}

func TestEmptyPlaintextRoundTrips(t *testing.T) {
	b := newBox(t)
	id, ct, err := b.Encrypt(nil, []byte("a"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := b.Decrypt(id, ct, []byte("a"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestReencryptMovesToActiveKey(t *testing.T) {
	k1, k2 := key(t), key(t)
	old, _ := New(map[string][]byte{"v1": k1}, "v1")
	id, ct, _ := old.Encrypt([]byte("secret"), []byte("aad"))

	rotated, _ := New(map[string][]byte{"v1": k1, "v2": k2}, "v2")
	nid, nct, changed, err := rotated.Reencrypt(id, ct, []byte("aad"))
	if err != nil || !changed || nid != "v2" {
		t.Fatalf("Reencrypt = %q, changed=%v, %v", nid, changed, err)
	}
	if got, err := rotated.Decrypt(nid, nct, []byte("aad")); err != nil || string(got) != "secret" {
		t.Fatalf("after rotation: %q, %v", got, err)
	}
	// The old key can be dropped once every row moved.
	only2, _ := New(map[string][]byte{"v2": k2}, "v2")
	if got, err := only2.Decrypt(nid, nct, []byte("aad")); err != nil || string(got) != "secret" {
		t.Fatalf("with only v2: %q, %v", got, err)
	}
	// Already on the active key: nothing to do.
	_, _, changed, err = rotated.Reencrypt(nid, nct, []byte("aad"))
	if err != nil || changed {
		t.Fatalf("second Reencrypt changed=%v err=%v", changed, err)
	}
}

func TestNewValidation(t *testing.T) {
	good := make([]byte, 32)
	for _, tc := range []struct {
		name   string
		keys   map[string][]byte
		active string
	}{
		{"no keys", nil, "v1"},
		{"active missing", map[string][]byte{"v1": good}, "v2"},
		{"short key", map[string][]byte{"v1": make([]byte, 16)}, "v1"},
		{"long key", map[string][]byte{"v1": make([]byte, 33)}, "v1"},
		{"empty id", map[string][]byte{"": good}, ""},
	} {
		if _, err := New(tc.keys, tc.active); err == nil {
			t.Errorf("%s: expected an error", tc.name)
		}
	}
}

func TestParseKeys(t *testing.T) {
	k1 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	k2 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
	got, err := ParseKeys("v1:" + k1 + ", v2:" + k2)
	if err != nil || len(got) != 2 || got["v2"][0] != 2 {
		t.Fatalf("ParseKeys = %v, %v", got, err)
	}
	short := base64.StdEncoding.EncodeToString(make([]byte, 16))
	for name, in := range map[string]string{
		"empty":       "",
		"no colon":    k1,
		"short key":   "v1:" + short,
		"not base64":  "v1:!!!!",
		"duplicate":   "v1:" + k1 + ",v1:" + k2,
		"empty id":    ":" + k1,
		"bad id char": "v 1:" + k1,
		"trailing":    "v1:" + k1 + ",",
	} {
		_, err := ParseKeys(in)
		if err == nil {
			t.Errorf("%s: expected an error", name)
			continue
		}
		// Error text must never echo key material.
		if strings.Contains(err.Error(), k1) || strings.Contains(err.Error(), k2) {
			t.Errorf("%s: error leaks key material: %v", name, err)
		}
	}
}
