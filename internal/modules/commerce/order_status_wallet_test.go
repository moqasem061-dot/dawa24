package commerce

import "testing"

// acceptedStatuses are the states a shipment is in only after its supplier took
// it: from these the goods can leave, so a wallet buyer must have been charged.
var acceptedStatuses = map[OrderStatus]bool{
	StatusProcessing: true, StatusConfirmed: true, StatusShipped: true, StatusInTransit: true,
	StatusOutForDelivery: true, StatusDelivered: true, StatusCompleted: true,
}

func TestChargesWalletOnEntry(t *testing.T) {
	want := map[OrderStatus]bool{
		StatusPending: false, StatusProcessing: true, StatusConfirmed: true, StatusOnHold: false,
		StatusShipped: true, StatusInTransit: true, StatusOutForDelivery: true, StatusDelivered: true,
		StatusCompleted: true, StatusCancelled: false, StatusFailed: false, StatusReturned: false,
		StatusRefunded: false, OrderStatus("bogus"): false,
	}
	for s, w := range want {
		if got := ChargesWalletOnEntry(s); got != w {
			t.Errorf("ChargesWalletOnEntry(%q) = %v, want %v", s, got, w)
		}
	}
}

// walletState is one shipment of a wallet order as the repository sees it.
type walletState struct {
	status  OrderStatus
	charges int
}

// step applies the repository's charge rule (postgres.updateShipmentStatus) to
// one transition: an uncharged shipment entering an accepted state is charged,
// and wallet_paid_at makes any further charge a no-op.
func (s walletState) step(to OrderStatus) walletState {
	next := walletState{status: to, charges: s.charges}
	if s.status != to && ChargesWalletOnEntry(to) && s.charges == 0 {
		next.charges++
	}
	return next
}

// Audit H3: every allowed edge of the status graph, walked from a new pending
// shipment, leaves a wallet buyer charged exactly once by the time the shipment is
// in any accepted state, and never charged twice, whichever way it got there.
func TestWalletChargedExactlyOnceOverEveryEdge(t *testing.T) {
	start := walletState{status: StatusPending}
	seen := map[walletState]bool{start: true}
	queue := []walletState{start}
	covered := map[[2]OrderStatus]bool{}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, to := range AllOrderStatuses {
			if to == cur.status || !IsValidStatusTransition(cur.status, to) {
				continue
			}
			covered[[2]OrderStatus{cur.status, to}] = true
			next := cur.step(to)
			if next.charges > 1 {
				t.Fatalf("%s -> %s charged the buyer %d times", cur.status, to, next.charges)
			}
			if acceptedStatuses[to] && next.charges != 1 {
				t.Fatalf("%s -> %s reached an accepted state with %d charges", cur.status, to, next.charges)
			}
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	// Every edge out of a status reachable from pending was exercised.
	reachable := map[OrderStatus]bool{}
	for s := range seen {
		reachable[s.status] = true
	}
	for from := range reachable {
		for _, to := range AllOrderStatuses {
			if from != to && IsValidStatusTransition(from, to) && !covered[[2]OrderStatus{from, to}] {
				t.Errorf("edge %s -> %s was never walked", from, to)
			}
		}
	}
	if len(covered) < 40 {
		t.Fatalf("walked only %d edges; the graph has more", len(covered))
	}
}
