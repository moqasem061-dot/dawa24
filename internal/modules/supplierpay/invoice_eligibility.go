package supplierpay

import "context"

type ConnectionAvailability interface {
	ConnectionsReady(context.Context, []int64) (map[int64]bool, error)
}
type Eligibility struct {
	Allowed     bool
	Unavailable []int64
}

func (s *InvoiceService) CheckoutEligibility(ctx context.Context, suppliers []int64) (Eligibility, error) {
	if !s.Enabled(ctx) || len(suppliers) == 0 {
		return Eligibility{Unavailable: suppliers}, nil
	}
	ready, err := s.Availability.ConnectionsReady(ctx, suppliers)
	if err != nil {
		return Eligibility{}, err
	}
	eligibility := Eligibility{Allowed: true}
	seen := map[int64]bool{}
	for _, id := range suppliers {
		if !seen[id] && !ready[id] {
			eligibility.Unavailable = append(eligibility.Unavailable, id)
			eligibility.Allowed = false
		}
		seen[id] = true
	}
	return eligibility, nil
}
