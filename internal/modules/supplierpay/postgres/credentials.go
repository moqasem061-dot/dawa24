package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
)

// This file stores and loads credential versions. Everything here handles
// ciphertext only: the service seals the secrets (internal/modules/supplierpay/
// credentials.go) before they reach the repository, and opens them after.

// insertCredentials writes one sealed version in the given state.
func insertCredentials(ctx context.Context, tx pgx.Tx, connectionID, organizationID, actor int64, s supplierpay.SealedCredentials, state supplierpay.CredentialState) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO supplierpay.credential_versions
			(connection_id, organization_id, version, state,
			 client_id_enc, client_secret_enc, signing_key_enc, key_id,
			 token_enc, token_key_id, token_expires_at, client_id_hint, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''), $11, $12, NULLIF($13::bigint, 0))`,
		connectionID, organizationID, s.Version, string(state),
		s.ClientIDEnc, s.ClientSecretEnc, s.SigningKeyEnc, s.KeyID,
		nilIfEmpty(s.TokenEnc), s.TokenKeyID, s.TokenExpiresAt, s.ClientIDHint, actor)
	return err
}

func nilIfEmpty(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return b
}

// LoadCredentials returns one stored version for the organization, still sealed.
func (r *Repository) LoadCredentials(ctx context.Context, organizationID int64, version int) (*supplierpay.SealedCredentials, error) {
	var (
		s        supplierpay.SealedCredentials
		tokenKey *string
	)
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT version, key_id, client_id_enc, client_secret_enc, signing_key_enc, client_id_hint,
			       token_enc, token_key_id, token_expires_at
			  FROM supplierpay.credential_versions
			 WHERE organization_id = $1 AND version = $2`, organizationID, version).
			Scan(&s.Version, &s.KeyID, &s.ClientIDEnc, &s.ClientSecretEnc, &s.SigningKeyEnc, &s.ClientIDHint,
				&s.TokenEnc, &tokenKey, &s.TokenExpiresAt)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, supplierpay.ErrNoConnection
	}
	if err != nil {
		return nil, err
	}
	if tokenKey != nil {
		s.TokenKeyID = *tokenKey
	}
	return &s, nil
}

// SaveToken caches a freshly issued access token for one version.
func (r *Repository) SaveToken(ctx context.Context, organizationID int64, version int, tokenEnc []byte, tokenKeyID string, expiresAt time.Time) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE supplierpay.credential_versions
			   SET token_enc = $3, token_key_id = $4, token_expires_at = $5
			 WHERE organization_id = $1 AND version = $2 AND state IN ('current', 'pending', 'retired')`,
			organizationID, version, tokenEnc, tokenKeyID, expiresAt)
		return err
	})
}
