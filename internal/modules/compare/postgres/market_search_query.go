package postgres

import (
	"fmt"
	"strings"

	"github.com/moqasem061-dot/dawa24/internal/modules/compare"
)

const marketRowSearch = `lower(platform.normalize_arabic(r.raw_name))`
const marketCatalogSearch = `lower(platform.normalize_arabic(COALESCE(cp.name->>'ar', '') || ' ' || COALESCE(cp.name->>'en', '')))`

// Each word must occur somewhere in the name, regardless of word order, and it
// matches as a substring of the normalised text (same expressions as migration
// 243).
//
// The wildcards sit outside platform.normalize_arabic. That function turns '%',
// '_' and '\' into spaces, so a pattern normalised whole lost its wildcards and
// matched only a name equal to the word. Normalising the word first removes
// every LIKE metacharacter, so the word needs no escaping, and a pharmacist's
// '%' or '_' is literal input.
func marketSearchFilter(filter compare.MarketDiscountsFilter) (string, []any) {
	query := strings.TrimSpace(filter.Query)
	if query == "" {
		return "", nil
	}
	args := []any{query}
	var rowTerms, catalogTerms []string
	for _, word := range strings.Fields(query) {
		args = append(args, word)
		param := fmt.Sprintf("('%%' || lower(platform.normalize_arabic($%d)) || '%%')", len(args))
		valid := fmt.Sprintf("length(platform.normalize_arabic($%d)) > 0 AND ", len(args))
		rowTerms = append(rowTerms, "("+valid+marketRowSearch+" LIKE "+param+")")
		catalogTerms = append(catalogTerms, "("+valid+marketCatalogSearch+" LIKE "+param+")")
	}
	args = append(args, filter.CatalogIDs)
	// The catalogue match is = ANY(ARRAY(subquery)), not IN (subquery). ARRAY()
	// makes it an InitPlan evaluated once, so every arm of the OR is a plain
	// indexable condition — the trigram index on the row name
	// (compare_file_rows_market_name_trgm) and the matched-product index
	// (compare_file_rows_matched_product) — and the planner can BitmapOr them.
	// With IN (subquery) the arm is a hashed SubPlan, no index can serve the OR,
	// and every search read every row of compare.file_rows through
	// platform.normalize_arabic: the count, the relevance sort and the search
	// box's dropdown all ran for seconds on production.
	clause := fmt.Sprintf(`(length($1::text) > 0 AND ((%s) OR r.matched_product_id = ANY(ARRAY(
		SELECT cp.id FROM catalog.products cp WHERE cp.deleted_at IS NULL AND (%s)
	)) OR r.matched_product_id = ANY($%d::bigint[])))`, strings.Join(rowTerms, " AND "), strings.Join(catalogTerms, " AND "), len(args))
	return clause, args
}

func marketRelevanceOrder(filter compare.MarketDiscountsFilter) string {
	if strings.TrimSpace(filter.Query) == "" {
		return ""
	}
	_, args := marketSearchFilter(filter)
	return fmt.Sprintf(`CASE
		WHEN %s = lower(platform.normalize_arabic($1)) THEN 0
		WHEN strpos(%s, lower(platform.normalize_arabic($1))) = 1 THEN 1
		WHEN r.matched_product_id = ANY($%d::bigint[]) THEN 2
		ELSE 3 END,
		array_position($%d::bigint[], r.matched_product_id) ASC NULLS LAST, `,
		marketRowSearch, marketRowSearch, len(args), len(args))
}
