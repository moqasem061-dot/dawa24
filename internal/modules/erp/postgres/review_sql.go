package postgres

// The review upsert statements (kept out of the loop for readability).
const (
	// The reason is refreshed with the payload: a code first parked for one
	// reason (say ERP_ITEM_DELETED_LINK) and flagged again for another must show
	// the current reason, not the first one.
	revUpsertSQL = `UPDATE erp.review_items SET payload = $4::jsonb, batch_id = NULLIF($5,0), candidates = $6::jsonb,
			reason_code = $7, updated_at = now()
		WHERE organization_id = $1 AND integration_id = $2 AND external_code = $3 AND state = 'open'`
	// revCloseOnLinkSQL closes the open review of a code a sync has just linked:
	// the question it asked is answered, so it must leave the review screens.
	// resolved_by stays NULL (the sync resolved it, not a person).
	revCloseOnLinkSQL = `UPDATE erp.review_items SET state = 'resolved',
			resolved_variant_id = NULLIF($4,0), resolved_product_id = $5, resolved_at = now(), updated_at = now()
		WHERE organization_id = $1 AND integration_id = $2 AND external_code = $3 AND state = 'open'`
	revInsertSQL = `INSERT INTO erp.review_items (organization_id, integration_id, external_code, payload, reason_code, batch_id, candidates)
		VALUES ($1, $2, $3, $4::jsonb, $5, NULLIF($6,0), $7::jsonb)`
)
