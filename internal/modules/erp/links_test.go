package erp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// fakeLinks is the LinkRepository of the service tests. It records the last
// call so a test can check the organization, integration and filter it got.
type fakeLinks struct {
	rows      []LinkedOffer
	err       error
	calls     int
	gotOrg    int64
	gotInteg  int64
	gotFilter LinkFilter
}

func (f *fakeLinks) ListProductLinks(_ context.Context, orgID, integrationID int64, filter LinkFilter) ([]LinkedOffer, error) {
	f.calls++
	f.gotOrg, f.gotInteg, f.gotFilter = orgID, integrationID, filter
	return f.rows, f.err
}

func linksPrincipal(scopes ...string) Principal {
	if len(scopes) == 0 {
		scopes = []string{ScopeProductsSync}
	}
	return decidePrincipal(7, 42, scopes...)
}

func TestListProductLinksUsesTheKeysOrganizationAndIntegration(t *testing.T) {
	repo := newFakeRepo()
	repo.rows = []LinkedOffer{{ID: 3, ExternalCode: "100245", VariantID: 91530}}
	svc := decideService(repo, nil)

	rows, err := svc.ListProductLinks(context.Background(), linksPrincipal(), LinkFilter{AfterID: 2, Code: " 100245 ", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ExternalCode != "100245" {
		t.Fatalf("rows = %+v", rows)
	}
	f := repo.fakeLinks
	if f.gotOrg != 7 || f.gotInteg != 1007 {
		t.Errorf("org, integration = %d, %d, want 7, 1007", f.gotOrg, f.gotInteg)
	}
	if f.gotFilter != (LinkFilter{AfterID: 2, Code: "100245", Limit: 10}) {
		t.Errorf("filter = %+v (the code is trimmed)", f.gotFilter)
	}
}

func TestListProductLinksCapsTheLimit(t *testing.T) {
	cases := []struct{ in, want int }{{0, SyncItemsPageDefault}, {-5, SyncItemsPageDefault}, {SyncItemsPageMax + 1, SyncItemsPageMax}, {25, 25}}
	for _, c := range cases {
		repo := newFakeRepo()
		if _, err := decideService(repo, nil).ListProductLinks(context.Background(), linksPrincipal(), LinkFilter{Limit: c.in}); err != nil {
			t.Fatal(err)
		}
		if got := repo.gotFilter.Limit; got != c.want {
			t.Errorf("limit %d -> %d, want %d", c.in, got, c.want)
		}
	}
}

func TestListProductLinksRefusals(t *testing.T) {
	pharmacy := linksPrincipal()
	pharmacy.OrgType = "pharmacy"
	cases := []struct {
		name   string
		p      Principal
		filter LinkFilter
		code   string
	}{
		{"scope missing", linksPrincipal(ScopeOrdersRead), LinkFilter{}, "ERP_SCOPE_MISSING"},
		{"pharmacy key", pharmacy, LinkFilter{}, "ERP_CAPABILITY_REQUIRED"},
		{"code too long", linksPrincipal(), LinkFilter{Code: strings.Repeat("9", maxLinkCode+1)}, "ERP_VALIDATION"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := newFakeRepo()
			_, err := decideService(repo, nil).ListProductLinks(context.Background(), c.p, c.filter)
			wantErpCode(t, err, c.code)
			if repo.calls != 0 {
				t.Error("a refused call reached the repository")
			}
		})
	}
}

func TestListProductLinksHidesRepositoryErrors(t *testing.T) {
	repo := newFakeRepo()
	repo.err = errors.New("connection refused: secret dsn")
	_, err := decideService(repo, nil).ListProductLinks(context.Background(), linksPrincipal(), LinkFilter{})
	e := wantErpCode(t, err, "ERP_INTERNAL")
	if strings.Contains(e.Error(), "dsn") {
		t.Errorf("error leaks the cause: %v", e)
	}
}

func TestLinkedOfferActive(t *testing.T) {
	cases := []struct {
		o    LinkedOffer
		want bool
	}{
		{LinkedOffer{Status: "active"}, true},
		{LinkedOffer{Status: "inactive"}, false},
		{LinkedOffer{Status: "active", Deleted: true}, false},
	}
	for _, c := range cases {
		if got := c.o.Active(); got != c.want {
			t.Errorf("%+v Active() = %v, want %v", c.o, got, c.want)
		}
	}
}
