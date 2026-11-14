package compare

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/moqasem061-dot/dawa24/internal/shared/productmatch"
)

// The search box's dropdown.
//
// Typing in the search box used to re-run the whole board on every pause. The
// box now asks this instead: a handful of lines, one per product, each saying
// how many offers the board holds for it, in how many warehouses, at what best
// discount and from what lowest public price. The board itself only changes
// when the reader commits (Enter, "view all", or picking a line).
//
// Decisions worth knowing:
//
//   - The dropdown reads the board, not a query of its own. It asks the same
//     service path the board's search does (listMarketRows: the indexed text
//     search, then the catalogue retry for a name spelt the way a sheet spells
//     it), for the first page in the board's default order (newest), and
//     folds those rows into lines in Go. A dedicated grouped SQL query used to sit here, under a
//     400 ms and then a 1.5 s deadline, and production answered "تعذّر جلب
//     الاقتراحات" on every keystroke while the board answered the same search.
//     Sharing the path means a suggestion can only name a row the board shows,
//     and never a private compare upload.
//   - Newest, not relevance. Relevance has to find every matching row before it
//     can sort them, which on production is a scan of every warehouse row and
//     left the dropdown on "جارٍ البحث..." indefinitely. Newest walks the upload
//     date index and stops as soon as it has a page, exactly as the board's
//     first page does.
//   - No deadline of its own. The board has none either; the request's own
//     context is the bound (the page aborts a stale request on the next
//     keystroke, which cancels its query) and so is the pool's
//     statement_timeout.
//   - No COUNT. The figures on a line (offers, warehouses, best discount,
//     lowest price) are over the rows read, which is every offer for all but
//     very broad searches.
//   - Prices are read live and never cached, the same rule as the board.

const (
	// MarketSuggestMinChars is the shortest query that asks the database.
	MarketSuggestMinChars = 2
	// MarketSuggestMaxChars matches the board's own query limit.
	MarketSuggestMaxChars = 128
	// MarketSuggestMaxItems is the most lines the dropdown shows.
	MarketSuggestMaxItems = 8

	// marketSuggestRows is how many board rows (one board page at its
	// largest size) the dropdown reads to build its lines.
	marketSuggestRows = 96
)

// ErrSuggestUnavailable means the board could not be read. It is not a reason
// to fail a page.
var ErrSuggestUnavailable = errors.New("compare: market suggestions unavailable")

// SuggestMarketDiscounts returns up to limit lines (at most
// MarketSuggestMaxItems) matching query on the public board. A query shorter
// than MarketSuggestMinChars characters returns nothing without touching the
// database.
func (s *Service) SuggestMarketDiscounts(ctx context.Context, query string, limit int) ([]MarketSuggestion, error) {
	query = marketQuery(query)
	if utf8.RuneCountInString(query) < MarketSuggestMinChars {
		return nil, nil
	}
	if limit <= 0 || limit > MarketSuggestMaxItems {
		limit = MarketSuggestMaxItems
	}
	res, _, err := s.listMarketRows(ctx, MarketDiscountsFilter{
		Query:  query,
		SortBy: "newest",
		Page:   1,
		Limit:  marketSuggestRows,
	})
	if err != nil {
		s.warn(ctx, "market board: suggestions unavailable", err)
		return nil, ErrSuggestUnavailable
	}
	return groupMarketSuggestions(res.Items, limit), nil
}

// groupMarketSuggestions folds board rows into at most limit dropdown lines:
// one per catalogue product, or, for offers no product was matched to, one per
// normalised file name. Lines keep the order in which their first row appeared,
// which is the board's order.
func groupMarketSuggestions(rows []*MarketDiscountRow, limit int) []MarketSuggestion {
	type line struct {
		s          MarketSuggestion
		warehouses map[string]struct{}
	}
	var order []string
	lines := map[string]*line{}
	for _, row := range rows {
		if row == nil {
			continue
		}
		var key string
		var productID *int64
		if row.InCatalog && row.MatchedProductID != nil {
			id := *row.MatchedProductID
			productID = &id
			key = "p:" + strconv.FormatInt(id, 10)
		} else {
			key = "n:" + productmatch.NormalizeText(row.ProductName)
		}
		l, ok := lines[key]
		if !ok {
			if len(order) >= limit {
				continue
			}
			l = &line{warehouses: map[string]struct{}{}}
			l.s.ProductID = productID
			if productID != nil {
				l.s.NameAR, l.s.NameEN = row.CatalogNameAR, row.CatalogNameEN
			}
			l.s.FileName = strings.TrimSpace(row.ProductName)
			l.s.LowestPrice = row.OriginalPrice
			lines[key] = l
			order = append(order, key)
		}
		l.s.Offers++
		l.warehouses[strings.ToLower(strings.TrimSpace(row.SupplierName))] = struct{}{}
		if row.DiscountPercent > l.s.BestDiscount {
			l.s.BestDiscount = row.DiscountPercent
		}
		if row.OriginalPrice.Minor() > 0 && (l.s.LowestPrice.Minor() <= 0 || row.OriginalPrice.Minor() < l.s.LowestPrice.Minor()) {
			l.s.LowestPrice = row.OriginalPrice
		}
	}
	out := make([]MarketSuggestion, 0, len(order))
	for _, key := range order {
		l := lines[key]
		l.s.Warehouses = len(l.warehouses)
		out = append(out, l.s)
	}
	return out
}
