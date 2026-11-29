package supplierpay

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

// Vault seals credentials for storage and opens them for one Stryve call. It is
// the only code that holds a supplier's secrets in plaintext, and only for the
// duration of the call that needs them.
type Vault struct {
	box  Secretbox
	repo ConnectionRepository
}

// NewVault builds a Vault over a key ring and the connection repository.
func NewVault(box Secretbox, repo ConnectionRepository) *Vault {
	return &Vault{box: box, repo: repo}
}

// Normalise trims the three fields and validates their length. It returns the
// cleaned values; the originals are never echoed in an error.
func Normalise(in PlainCredentials) (PlainCredentials, error) {
	out := PlainCredentials{
		ClientID:     strings.TrimSpace(in.ClientID),
		ClientSecret: strings.TrimSpace(in.ClientSecret),
		SigningKey:   strings.TrimSpace(in.SigningKey),
	}
	if out.ClientID == "" || out.ClientSecret == "" || out.SigningKey == "" {
		return PlainCredentials{}, ErrFieldRequired
	}
	if len(out.ClientID) > MaxCredentialLen || len(out.ClientSecret) > MaxCredentialLen || len(out.SigningKey) > MaxCredentialLen {
		return PlainCredentials{}, ErrFieldTooLong
	}
	return out, nil
}

// Seal encrypts the three credential fields for one organization and version.
// Each field gets its own AAD, so a ciphertext cannot be moved to another field,
// organization or version.
func (v *Vault) Seal(organizationID int64, version int, p PlainCredentials) (SealedCredentials, error) {
	keyID, clientID, err := v.box.Encrypt([]byte(p.ClientID), CredentialAAD(organizationID, ColClientID, version))
	if err != nil {
		return SealedCredentials{}, fmt.Errorf("supplierpay: seal client id: %w", err)
	}
	// One Encrypt call per field uses the active key each time; all three
	// therefore carry the same key id unless the ring changed between calls,
	// which the check below turns into an error rather than a silent mix.
	id2, secret, err := v.box.Encrypt([]byte(p.ClientSecret), CredentialAAD(organizationID, ColClientSecret, version))
	if err != nil {
		return SealedCredentials{}, fmt.Errorf("supplierpay: seal client secret: %w", err)
	}
	id3, signing, err := v.box.Encrypt([]byte(p.SigningKey), CredentialAAD(organizationID, ColSigningKey, version))
	if err != nil {
		return SealedCredentials{}, fmt.Errorf("supplierpay: seal signing key: %w", err)
	}
	if id2 != keyID || id3 != keyID {
		return SealedCredentials{}, errors.New("supplierpay: the active encryption key changed while sealing")
	}
	return SealedCredentials{
		Version: version, KeyID: keyID,
		ClientIDEnc: clientID, ClientSecretEnc: secret, SigningKeyEnc: signing,
		ClientIDHint: ClientIDHint(p.ClientID),
	}, nil
}

// SealToken attaches an access token, sealed under its own key id.
func (v *Vault) SealToken(organizationID int64, s *SealedCredentials, tok stryve.Token) error {
	keyID, ct, err := v.box.Encrypt([]byte(tok.AccessToken), CredentialAAD(organizationID, ColToken, s.Version))
	if err != nil {
		return fmt.Errorf("supplierpay: seal token: %w", err)
	}
	exp := tok.ExpiresAt
	s.TokenEnc, s.TokenKeyID, s.TokenExpiresAt = ct, keyID, &exp
	return nil
}

// Open decrypts one stored version into the credentials a Stryve call needs. The
// token callback persists a refreshed token, sealed. The returned value prints
// as "[redacted]" and must not be stored or logged.
func (v *Vault) Open(ctx context.Context, connectionID, organizationID int64, version int) (stryve.Credentials, error) {
	s, err := v.repo.LoadCredentials(ctx, organizationID, version)
	if err != nil {
		return stryve.Credentials{}, err
	}
	return v.open(ctx, connectionID, organizationID, s)
}

func (v *Vault) open(ctx context.Context, connectionID, organizationID int64, s *SealedCredentials) (stryve.Credentials, error) {
	clientID, err := v.box.Decrypt(s.KeyID, s.ClientIDEnc, CredentialAAD(organizationID, ColClientID, s.Version))
	if err != nil {
		return stryve.Credentials{}, fmt.Errorf("supplierpay: open client id: %w", err)
	}
	secret, err := v.box.Decrypt(s.KeyID, s.ClientSecretEnc, CredentialAAD(organizationID, ColClientSecret, s.Version))
	if err != nil {
		return stryve.Credentials{}, fmt.Errorf("supplierpay: open client secret: %w", err)
	}
	signing, err := v.box.Decrypt(s.KeyID, s.SigningKeyEnc, CredentialAAD(organizationID, ColSigningKey, s.Version))
	if err != nil {
		return stryve.Credentials{}, fmt.Errorf("supplierpay: open signing key: %w", err)
	}
	cred := stryve.Credentials{
		ConnectionID: connectionID,
		ClientID:     string(clientID), ClientSecret: string(secret), SigningKey: string(signing),
	}
	secretbox.Zero(clientID)
	secretbox.Zero(secret)
	secretbox.Zero(signing)
	// A cached token that cannot be opened is simply not used: Stryve issues
	// another one.
	if len(s.TokenEnc) > 0 && s.TokenKeyID != "" {
		if tok, err := v.box.Decrypt(s.TokenKeyID, s.TokenEnc, CredentialAAD(organizationID, ColToken, s.Version)); err == nil {
			cred.AccessToken = string(tok)
			secretbox.Zero(tok)
			if s.TokenExpiresAt != nil {
				cred.TokenExpiresAt = *s.TokenExpiresAt
			}
		}
	}
	version := s.Version
	cred.OnToken = func(t stryve.Token) {
		// Detached from the request's cancellation, but still carrying its
		// tenant: the token is worth keeping even when the call that obtained
		// it is cancelled a moment later.
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		keyID, ct, err := v.box.Encrypt([]byte(t.AccessToken), CredentialAAD(organizationID, ColToken, version))
		if err != nil {
			return
		}
		_ = v.repo.SaveToken(saveCtx, organizationID, version, ct, keyID, t.ExpiresAt)
	}
	return cred, nil
}
