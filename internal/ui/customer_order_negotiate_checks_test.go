package ui

import (
	"testing"
	"time"

	"github.com/moqasem061-dot/dawa24/internal/modules/catalog"
	"github.com/moqasem061-dot/dawa24/internal/modules/org"
)

// Audit M9: a negotiation order needs a real, negotiable variant and a branch
// of the buyer.
func TestNegotiationVariantOK(t *testing.T) {
	good := func() *catalog.ProductVariant {
		return &catalog.ProductVariant{ID: 7, ProductID: 3, OrganizationID: 9, IsNegotiable: true, Status: catalog.StatusActive}
	}
	now := time.Now()
	tests := []struct {
		name string
		mod  func(*catalog.ProductVariant) *catalog.ProductVariant
		ok   bool
	}{
		{"negotiable active variant", func(v *catalog.ProductVariant) *catalog.ProductVariant { return v }, true},
		{"no variant (variant_id=0 or unknown)", func(*catalog.ProductVariant) *catalog.ProductVariant { return nil }, false},
		{"not negotiable", func(v *catalog.ProductVariant) *catalog.ProductVariant { v.IsNegotiable = false; return v }, false},
		{"inactive", func(v *catalog.ProductVariant) *catalog.ProductVariant { v.Status = catalog.StatusInactive; return v }, false},
		{"pending review", func(v *catalog.ProductVariant) *catalog.ProductVariant { v.Status = catalog.StatusPending; return v }, false},
		{"deleted", func(v *catalog.ProductVariant) *catalog.ProductVariant { v.DeletedAt = &now; return v }, false},
		{"no supplier on the variant", func(v *catalog.ProductVariant) *catalog.ProductVariant { v.OrganizationID = 0; return v }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := negotiationVariantOK(tt.mod(good())); got != tt.ok {
				t.Fatalf("ok = %v, want %v", got, tt.ok)
			}
		})
	}
}

func TestBranchBelongsToOrg(t *testing.T) {
	tests := []struct {
		name  string
		b     *org.Branch
		orgID int64
		want  bool
	}{
		{"own active branch", &org.Branch{OrganizationID: 5, Status: "active"}, 5, true},
		{"another company's branch", &org.Branch{OrganizationID: 6, Status: "active"}, 5, false},
		{"own suspended branch", &org.Branch{OrganizationID: 5, Status: "suspended"}, 5, false},
		{"own inactive branch", &org.Branch{OrganizationID: 5, Status: "inactive"}, 5, false},
		{"unknown branch", nil, 5, false},
		{"caller has no organization", &org.Branch{OrganizationID: 0, Status: "active"}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := branchBelongsToOrg(tt.b, tt.orgID); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
