package compare

import (
	"context"
	"errors"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// The header's "highest discount" describes the whole filtered board, so it
// comes from the same cached scan as the count, not from the page on show.
func TestMarketBoardCarriesTheBoardWideMaximumDiscount(t *testing.T) {
	repo := &countingMarketRepo{total: 500, rows: 24, maxDiscount: 63}
	svc := &Service{repo: repo}
	svc.SetCache(newFakeCache())

	for i := 0; i < 2; i++ {
		res, err := svc.ListMarketDiscounts(context.Background(), MarketDiscountsFilter{Limit: 24, Page: 1 + i})
		if err != nil {
			t.Fatal(err)
		}
		if !res.TotalKnown || res.TotalCount != 500 || res.MaxDiscount != 63 {
			t.Fatalf("page %d: known=%v total=%d max=%v, want a known 500 rows and a maximum of 63", res.Page, res.TotalKnown, res.TotalCount, res.MaxDiscount)
		}
	}
	if repo.counts != 1 {
		t.Fatalf("counted %d times, want the maximum to share the count's cached scan", repo.counts)
	}
}

// When the count cannot be read the maximum is unknown too, and the page says
// so (TotalKnown) instead of printing the page's own best discount.
func TestMarketBoardMaximumIsUnknownWithoutACount(t *testing.T) {
	svc := &Service{repo: &countingMarketRepo{rows: 3, maxDiscount: 63, countErr: errors.New("budget exceeded")}}
	res, err := svc.ListMarketDiscounts(context.Background(), MarketDiscountsFilter{Limit: 24, Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalKnown || res.MaxDiscount != 0 {
		t.Fatalf("known=%v max=%v, want unknown with no invented maximum", res.TotalKnown, res.MaxDiscount)
	}
}

// A product filter is part of the count's identity: counting product 7 must
// never be answered with the count cached for product 9.
func TestMarketCountKeyIncludesTheProductFilter(t *testing.T) {
	seven, nine := int64(7), int64(9)
	a := marketFilterFingerprint(MarketDiscountsFilter{ProductID: &seven})
	b := marketFilterFingerprint(MarketDiscountsFilter{ProductID: &nine})
	none := marketFilterFingerprint(MarketDiscountsFilter{})
	if a == b || a == none || b == none {
		t.Fatalf("fingerprints collide: %s %s %s", a, b, none)
	}
}

type productNamingRepo struct {
	countingMarketRepo
	names int
}

func (r *productNamingRepo) MarketProductNames(context.Context, int64) (string, string, error) {
	r.names++
	return "بانادول", "Panadol", nil
}

func TestMarketBoardNamesTheFilteredProduct(t *testing.T) {
	id := int64(7)
	repo := &productNamingRepo{countingMarketRepo: countingMarketRepo{total: 0, rows: 0}}
	svc := &Service{repo: repo}
	res, err := svc.ListMarketDiscounts(context.Background(), MarketDiscountsFilter{ProductID: &id, Limit: 24, Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.ProductNameAR != "بانادول" || res.ProductNameEN != "Panadol" {
		t.Fatalf("product names = %q / %q, want the lookup's names even on an empty page", res.ProductNameAR, res.ProductNameEN)
	}
	// No filter, no lookup.
	repo.names = 0
	if _, err := svc.ListMarketDiscounts(context.Background(), MarketDiscountsFilter{Limit: 24, Page: 1}); err != nil {
		t.Fatal(err)
	}
	if repo.names != 0 {
		t.Fatalf("looked up a product name %d times without a product filter", repo.names)
	}
}

// boardRowsRepo answers the board's listing with fixed rows and records the
// filter it was asked with, so the dropdown can be checked against the board.
type boardRowsRepo struct {
	countingMarketRepo
	calls   int
	got     MarketDiscountsFilter
	items   []*MarketDiscountRow
	failing bool
}

func (r *boardRowsRepo) ListMarketDiscounts(_ context.Context, f MarketDiscountsFilter) (*MarketDiscountsResult, error) {
	r.calls++
	r.got = f
	if r.failing {
		return nil, errors.New("connection refused")
	}
	return &MarketDiscountsResult{Items: r.items, Page: 1, Limit: f.Limit, TotalPages: 1}, nil
}

func TestSuggestMarketDiscounts(t *testing.T) {
	row := func(name string, pid int64) *MarketDiscountRow {
		r := &MarketDiscountRow{ProductName: name, SupplierName: name, OriginalPrice: money.MustParse("1.00")}
		if pid > 0 {
			r.MatchedProductID, r.InCatalog = &pid, true
		}
		return r
	}
	t.Run("a one-character query never reaches the database", func(t *testing.T) {
		repo := &boardRowsRepo{items: []*MarketDiscountRow{row("x", 0)}}
		for _, q := range []string{"", "  ", "ب", " b "} {
			out, err := (&Service{repo: repo}).SuggestMarketDiscounts(context.Background(), q, 8)
			if err != nil || len(out) != 0 {
				t.Fatalf("q=%q: out=%v err=%v, want nothing", q, out, err)
			}
		}
		if repo.calls != 0 {
			t.Fatalf("database called %d times for queries under two characters", repo.calls)
		}
	})
	t.Run("it reads the board's own search, first page in the board's default order", func(t *testing.T) {
		repo := &boardRowsRepo{}
		if _, err := (&Service{repo: repo}).SuggestMarketDiscounts(context.Background(), "  يوني   500 ", 8); err != nil {
			t.Fatal(err)
		}
		if repo.got.Query != "يوني 500" || repo.got.SortBy != "newest" || repo.got.Page != 1 || repo.got.Limit != 96 {
			t.Fatalf("board asked with %+v, want the normalised query, newest, page 1 of 96", repo.got)
		}
	})
	t.Run("two Arabic characters are enough, and the lines are capped at eight", func(t *testing.T) {
		var many []*MarketDiscountRow
		for i := 0; i < 20; i++ {
			many = append(many, row("n", int64(i+1)))
		}
		repo := &boardRowsRepo{items: many}
		out, err := (&Service{repo: repo}).SuggestMarketDiscounts(context.Background(), "بن", 50)
		if err != nil {
			t.Fatal(err)
		}
		if len(out) != MarketSuggestMaxItems {
			t.Fatalf("returned %d lines, want %d", len(out), MarketSuggestMaxItems)
		}
	})
	t.Run("a board failure is the unavailable sentinel, never a raw error", func(t *testing.T) {
		repo := &boardRowsRepo{failing: true}
		_, err := (&Service{repo: repo}).SuggestMarketDiscounts(context.Background(), "panadol", 8)
		if !errors.Is(err, ErrSuggestUnavailable) {
			t.Fatalf("err = %v, want ErrSuggestUnavailable", err)
		}
	})
}

func TestGroupMarketSuggestions(t *testing.T) {
	pid := int64(7)
	rows := []*MarketDiscountRow{
		{ProductName: "بانادول اكسترا", InCatalog: true, MatchedProductID: &pid, CatalogNameAR: "بانادول", SupplierName: "A", OriginalPrice: money.MustParse("50.00"), DiscountPercent: 10},
		{ProductName: "panadol x", SupplierName: "C", OriginalPrice: money.MustParse("9.00"), DiscountPercent: 5},
		{ProductName: "بانادول", InCatalog: true, MatchedProductID: &pid, SupplierName: "B", OriginalPrice: money.MustParse("40.00"), DiscountPercent: 30},
		{ProductName: " panadol x ", SupplierName: "c", OriginalPrice: money.MustParse("8.50"), DiscountPercent: 0},
		{ProductName: "other", SupplierName: "D", OriginalPrice: money.MustParse("1.00")},
	}
	got := groupMarketSuggestions(rows, 2)
	if len(got) != 2 {
		t.Fatalf("want 2 lines (limit), got %d", len(got))
	}
	p := got[0]
	if p.ProductID == nil || *p.ProductID != 7 || p.NameAR != "بانادول" || p.Offers != 2 || p.Warehouses != 2 || p.BestDiscount != 30 || p.LowestPrice.String() != "40.00" {
		t.Errorf("product line wrong: %+v", p)
	}
	u := got[1]
	if u.ProductID != nil || u.Offers != 2 || u.Warehouses != 1 || u.BestDiscount != 5 || u.LowestPrice.String() != "8.50" {
		t.Errorf("unmatched line wrong: %+v", u)
	}
}

func TestMarketSuggestionDisplayName(t *testing.T) {
	s := MarketSuggestion{NameAR: "بانادول", NameEN: "Panadol", FileName: "panadol 500 file"}
	if s.DisplayName("ar") != "بانادول" || s.DisplayName("en") != "Panadol" {
		t.Errorf("catalogue names by language: %q / %q", s.DisplayName("ar"), s.DisplayName("en"))
	}
	if (MarketSuggestion{NameAR: "بانادول", FileName: "f"}).DisplayName("en") != "بانادول" {
		t.Error("English reader with only an Arabic catalogue name must still see it")
	}
	if (MarketSuggestion{FileName: "from the file"}).DisplayName("ar") != "from the file" {
		t.Error("an unmatched line shows the file's own name")
	}
}
