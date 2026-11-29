package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// KeySize is the size of every key in bytes (AES-256).
const KeySize = 32

const nonceSize = 12

var (
	// ErrDecrypt is returned for any failure to open a ciphertext: wrong key,
	// wrong associated data, tampering, truncation. It is deliberately one
	// error so callers cannot build an oracle out of the difference.
	ErrDecrypt = errors.New("secretbox: cannot decrypt")
	// ErrUnknownKey means the ciphertext names a key id this ring does not hold.
	ErrUnknownKey = errors.New("secretbox: unknown key id")
)

var keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// Box encrypts with the active key and decrypts with any key in the ring.
// It is safe for concurrent use.
type Box struct {
	aeads  map[string]cipher.AEAD
	active string
}

// New builds a key ring. Every key must be exactly 32 bytes and active must
// name one of them. The key bytes are copied.
func New(keys map[string][]byte, active string) (*Box, error) {
	if len(keys) == 0 {
		return nil, errors.New("secretbox: no keys configured")
	}
	aeads := make(map[string]cipher.AEAD, len(keys))
	for id, k := range keys {
		if !keyIDPattern.MatchString(id) {
			return nil, fmt.Errorf("secretbox: invalid key id %q", id)
		}
		if len(k) != KeySize {
			return nil, fmt.Errorf("secretbox: key %q must be %d bytes", id, KeySize)
		}
		block, err := aes.NewCipher(k)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q: %w", id, err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q: %w", id, err)
		}
		aeads[id] = gcm
	}
	if _, ok := aeads[active]; !ok {
		return nil, fmt.Errorf("secretbox: active key id %q is not in the key ring", active)
	}
	return &Box{aeads: aeads, active: active}, nil
}

// ActiveKeyID is the id new ciphertexts are written under.
func (b *Box) ActiveKeyID() string { return b.active }

// Encrypt seals plain under the active key. aad is authenticated but not
// stored: callers rebuild it from the row it belongs to, so a ciphertext cannot
// be moved to another row or column. The returned bytes are nonce||ciphertext.
func (b *Box) Encrypt(plain, aad []byte) (keyID string, ct []byte, err error) {
	gcm := b.aeads[b.active]
	nonce := make([]byte, nonceSize, nonceSize+len(plain)+gcm.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return "", nil, fmt.Errorf("secretbox: nonce: %w", err)
	}
	return b.active, gcm.Seal(nonce, nonce, plain, aad), nil
}

// Decrypt opens a ciphertext written by Encrypt under keyID with the same aad.
func (b *Box) Decrypt(keyID string, ct, aad []byte) ([]byte, error) {
	gcm, ok := b.aeads[keyID]
	if !ok {
		return nil, ErrUnknownKey
	}
	if len(ct) < nonceSize+gcm.Overhead() {
		return nil, ErrDecrypt
	}
	plain, err := gcm.Open(nil, ct[:nonceSize], ct[nonceSize:], aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// Reencrypt moves a ciphertext to the active key. changed is false (and the
// input is returned untouched) when it is already under the active key.
func (b *Box) Reencrypt(keyID string, ct, aad []byte) (newKeyID string, newCT []byte, changed bool, err error) {
	if keyID == b.active {
		// Still prove the ciphertext is readable so rotation never reports
		// success over a row it could not open.
		plain, err := b.Decrypt(keyID, ct, aad)
		if err != nil {
			return "", nil, false, err
		}
		Zero(plain)
		return keyID, ct, false, nil
	}
	plain, err := b.Decrypt(keyID, ct, aad)
	if err != nil {
		return "", nil, false, err
	}
	defer Zero(plain)
	newKeyID, newCT, err = b.Encrypt(plain, aad)
	if err != nil {
		return "", nil, false, err
	}
	return newKeyID, newCT, true, nil
}

// Zero overwrites a buffer. Go gives no guarantee that copies are not left
// behind, so this narrows the window; it does not close it.
func Zero(p []byte) {
	for i := range p {
		p[i] = 0
	}
}

// ParseKeys parses "id:base64,id:base64". Errors never echo key material.
func ParseKeys(s string) (map[string][]byte, error) {
	if strings.TrimSpace(s) == "" {
		return nil, errors.New("secretbox: key list is empty")
	}
	out := make(map[string][]byte)
	for i, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		id, enc, ok := strings.Cut(part, ":")
		if !ok {
			return nil, fmt.Errorf("secretbox: key entry %d must look like id:base64", i+1)
		}
		id, enc = strings.TrimSpace(id), strings.TrimSpace(enc)
		if !keyIDPattern.MatchString(id) {
			return nil, fmt.Errorf("secretbox: key entry %d has an invalid id", i+1)
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("secretbox: key id %q appears twice", id)
		}
		raw, err := decodeKey(enc)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q is not valid base64", id)
		}
		if len(raw) != KeySize {
			return nil, fmt.Errorf("secretbox: key %q must decode to %d bytes", id, KeySize)
		}
		out[id] = raw
	}
	return out, nil
}

func decodeKey(enc string) ([]byte, error) {
	for _, e := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if raw, err := e.DecodeString(enc); err == nil {
			return raw, nil
		}
	}
	return nil, errors.New("not base64")
}
