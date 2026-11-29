package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"io"
)

type rotationRow struct {
	ID, OrgID                                 int64
	Version                                   int
	KeyID                                     string
	ClientID, ClientSecret, SigningKey, Token []byte
	TokenKeyID                                *string
}

func rotateCredentialRow(box *secretbox.Box, row rotationRow) (rotationRow, bool, error) {
	changed := false
	for _, field := range []struct {
		column string
		value  *[]byte
	}{{supplierpay.ColClientID, &row.ClientID}, {supplierpay.ColClientSecret, &row.ClientSecret}, {supplierpay.ColSigningKey, &row.SigningKey}} {
		_, encrypted, didChange, err := box.Reencrypt(row.KeyID, *field.value, supplierpay.CredentialAAD(row.OrgID, field.column, row.Version))
		if err != nil {
			return rotationRow{}, false, fmt.Errorf("credential version %d cannot be opened", row.ID)
		}
		*field.value = encrypted
		changed = changed || didChange
	}
	row.KeyID = box.ActiveKeyID()
	if row.TokenKeyID != nil {
		key, encrypted, didChange, err := box.Reencrypt(*row.TokenKeyID, row.Token, supplierpay.CredentialAAD(row.OrgID, supplierpay.ColToken, row.Version))
		if err != nil {
			return rotationRow{}, false, fmt.Errorf("credential version %d token cannot be opened", row.ID)
		}
		row.TokenKeyID = &key
		row.Token = encrypted
		changed = changed || didChange
	}
	return row, changed, nil
}

func runSecretsRotate(ctx context.Context, db *database.DB, cfg *config.Config, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("secrets rotate", flag.ContinueOnError)
	flags.SetOutput(out)
	dryRun := flags.Bool("dry-run", false, "Verify and count credential versions without writing")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("usage: cli secrets rotate [--dry-run]")
	}
	box, err := secretbox.FromMaterial(cfg.Secrets.Keys(), cfg.Secrets.ActiveKeyID)
	if err != nil {
		return err
	}
	count, changed := 0, 0
	// AsSystem: explicit operator maintenance rotates all suppliers' encrypted
	// versions atomically. Only IDs, counts and key IDs reach output/audit.
	err = db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		var cursor int64
		for {
			rows, err := tx.Query(ctx, `SELECT id,organization_id,version,key_id,client_id_enc,client_secret_enc,signing_key_enc,token_enc,token_key_id
    FROM supplierpay.credential_versions WHERE id>$1 ORDER BY id LIMIT 100 FOR UPDATE`, cursor)
			if err != nil {
				return err
			}
			var batch []rotationRow
			for rows.Next() {
				var row rotationRow
				if err := rows.Scan(&row.ID, &row.OrgID, &row.Version, &row.KeyID, &row.ClientID, &row.ClientSecret, &row.SigningKey, &row.Token, &row.TokenKeyID); err != nil {
					rows.Close()
					return err
				}
				batch = append(batch, row)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			if len(batch) == 0 {
				break
			}
			for _, row := range batch {
				cursor = row.ID
				count++
				rotated, didChange, err := rotateCredentialRow(box, row)
				if err != nil {
					return err
				}
				if !didChange {
					continue
				}
				changed++
				if *dryRun {
					continue
				}
				if _, err := tx.Exec(ctx, `UPDATE supplierpay.credential_versions SET key_id=$2,client_id_enc=$3,client_secret_enc=$4,signing_key_enc=$5,token_enc=$6,token_key_id=$7 WHERE id=$1`, rotated.ID, rotated.KeyID, rotated.ClientID, rotated.ClientSecret, rotated.SigningKey, rotated.Token, rotated.TokenKeyID); err != nil {
					return err
				}
			}
		}
		if *dryRun {
			return nil
		}
		return database.WriteAudit(ctx, tx, database.AuditEntry{ActorKind: "system", Action: "secrets.supplierpay.rotated", EntityType: "supplierpay_credential_versions", EntityID: "all", After: map[string]any{"active_key_id": box.ActiveKeyID(), "verified": count, "rotated": changed}})
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Credential versions verified: %d; requiring rotation: %d; dry-run: %t\n", count, changed, *dryRun)
	return err
}
