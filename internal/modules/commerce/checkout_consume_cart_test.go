package commerce

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// claimingRepo behaves like the Postgres repository for a checkout that
// consumes the cart: the first order empties it, the second is refused.
type claimingRepo struct {
	*mockCommerceRepo
	cartFull bool
	placed   int
	consumed []bool
}

func (r *claimingRepo) CreateOrder(ctx context.Context, o *Order, s []*OrderShipment, l []*OrderLine) error {
	r.consumed = append(r.consumed, o.ConsumeCart)
	if o.ConsumeCart {
		if !r.cartFull {
			return apperr.Conflict("checkout.cart_already_submitted", "already submitted")
		}
		r.cartFull = false
	}
	r.placed++
	return r.mockCommerceRepo.CreateOrder(ctx, o, s, l)
}

// Audit M6: a double-submitted checkout places one order.
func TestDoubleSubmittedCheckoutPlacesOneOrder(t *testing.T) {
	repo := &claimingRepo{mockCommerceRepo: newMockCommerceRepo(), cartFull: true}
	svc := NewService(repo, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pid := int64(101)
	in := CheckoutInput{
		CustomerID: 123, PaymentMethod: "cash_on_delivery", ConsumeCart: true,
		Items: []CheckoutLineItem{{
			VendorOrgID: 10, ProductID: &pid, ProductName: i18n.New("بانادول", "Panadol"),
			UnitPrice: money.MustParse("20.00"), Quantity: 3,
		}},
	}
	if _, err := svc.Checkout(context.Background(), in); err != nil {
		t.Fatalf("first submit: %v", err)
	}
	_, err := svc.Checkout(context.Background(), in)
	if apperr.KindOf(err) != apperr.KindConflict {
		t.Fatalf("second submit: want conflict, got %v", err)
	}
	if repo.placed != 1 {
		t.Fatalf("orders placed = %d, want 1", repo.placed)
	}

	// A checkout that is not placed from the cart (REST, negotiation) never claims it.
	in.ConsumeCart = false
	repo.cartFull = false
	if _, err := svc.Checkout(context.Background(), in); err != nil {
		t.Fatalf("non-cart checkout: %v", err)
	}
	if repo.consumed[len(repo.consumed)-1] {
		t.Error("a checkout without ConsumeCart claimed the cart")
	}
}
