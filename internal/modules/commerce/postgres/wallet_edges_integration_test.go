package postgres_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// countingPayer records every wallet debit per shipment and its amount.
type countingPayer struct {
	mu      sync.Mutex
	debits  map[int64]int
	amounts map[int64]money.Amount
}

func (p *countingPayer) DebitOrderShipment(_ context.Context, _ pgx.Tx, walletUserID, _, shipmentID int64, amount money.Amount, _ string, _ int64) error {
	if walletUserID <= 0 {
		return fmt.Errorf("no payer")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.debits[shipmentID]++
	p.amounts[shipmentID] = amount
	return nil
}

// echoRefunder credits whatever the cap allows; the edge test counts debits only.
type echoRefunder struct{}

func (echoRefunder) CreditOrderRefund(_ context.Context, _ pgx.Tx, _ int64, capAmount *money.Amount, _, _ string, _ int64) (money.Amount, error) {
	if capAmount == nil {
		return money.Zero, nil
	}
	return *capAmount, nil
}

func (echoRefunder) OrderNetDebit(context.Context, pgx.Tx, int64) (money.Amount, error) {
	return money.Zero, nil
}

// pathTo returns a shortest allowed path of statuses from pending to target,
// pending included.
func pathTo(target commerce.OrderStatus) []commerce.OrderStatus {
	prev := map[commerce.OrderStatus]commerce.OrderStatus{}
	seen := map[commerce.OrderStatus]bool{commerce.StatusPending: true}
	queue := []commerce.OrderStatus{commerce.StatusPending}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == target {
			path := []commerce.OrderStatus{cur}
			for cur != commerce.StatusPending {
				cur = prev[cur]
				path = append([]commerce.OrderStatus{cur}, path...)
			}
			return path
		}
		for _, to := range commerce.AllOrderStatuses {
			if !seen[to] && commerce.IsValidStatusTransition(cur, to) {
				seen[to] = true
				prev[to] = cur
				queue = append(queue, to)
			}
		}
	}
	return nil
}

// Audit H3: for every allowed edge of the status graph, a wallet shipment walked
// from pending through the real repository is charged exactly once if it ever
// reached an accepted state (processing, confirmed, shipped, delivered, ...), and
// never otherwise. Skipping confirmation (pending -> shipped) no longer ships for
// free, and a later confirmation does not charge again.
func TestWalletShipmentChargedOnceOverEveryEdge(t *testing.T) {
	db := getTestDB(t)
	defer db.Close()
	resetCommerceFixtures(t, db)
	payer := &countingPayer{debits: map[int64]int{}, amounts: map[int64]money.Amount{}}
	repo := postgres.NewRepository(db).WithWalletPayer(payer).WithWalletRefunder(echoRefunder{})
	ctx := context.Background()
	goods := money.MustParse("125.50")

	edges := 0
	for _, from := range commerce.AllOrderStatuses {
		path := pathTo(from)
		if path == nil {
			continue
		}
		for _, to := range commerce.AllOrderStatuses {
			if to == from || !commerce.IsValidStatusTransition(from, to) {
				continue
			}
			edges++
			orderID, shipmentID := insertWalletEdgeOrder(t, db, goods)
			walk := append(append([]commerce.OrderStatus{}, path...), to)
			accepted := false
			for i := 1; i < len(walk); i++ {
				f, tt := walk[i-1], walk[i]
				fs := string(f)
				h := commerce.OrderStatusHistory{OrderID: orderID, ShipmentID: &shipmentID, FromStatus: &fs, ToStatus: string(tt)}
				if err := repo.UpdateShipmentStatusWithWallet(ctx, shipmentID, f, tt, h, testCommerceUserID, nil); err != nil {
					t.Fatalf("edge %s->%s: step %s->%s: %v", from, to, f, tt, err)
				}
				if commerce.ChargesWalletOnEntry(tt) {
					accepted = true
				}
			}
			want := 0
			if accepted {
				want = 1
			}
			if got := payer.debits[shipmentID]; got != want {
				t.Errorf("path %v: buyer debited %d times, want %d", walk, got, want)
			}
			if want == 1 && payer.amounts[shipmentID].Minor() != goods.Minor() {
				t.Errorf("path %v: debited %s, want %s", walk, payer.amounts[shipmentID], goods)
			}
			if paid := walletPaidAtSet(t, db, shipmentID); paid != accepted {
				t.Errorf("path %v: wallet_paid_at set = %v, want %v", walk, paid, accepted)
			}
		}
	}
	if edges < 40 {
		t.Fatalf("walked %d edges; the status graph has more", edges)
	}
}

// Without a known payer, a move that would charge is refused and the shipment
// stays where it was: a pending wallet shipment cannot be shipped unpaid.
func TestWalletShipmentWithoutPayerCannotShip(t *testing.T) {
	db := getTestDB(t)
	defer db.Close()
	resetCommerceFixtures(t, db)
	payer := &countingPayer{debits: map[int64]int{}, amounts: map[int64]money.Amount{}}
	repo := postgres.NewRepository(db).WithWalletPayer(payer).WithWalletRefunder(echoRefunder{})
	orderID, shipmentID := insertWalletEdgeOrder(t, db, money.MustParse("40.00"))
	from := string(commerce.StatusPending)
	h := commerce.OrderStatusHistory{OrderID: orderID, ShipmentID: &shipmentID, FromStatus: &from, ToStatus: string(commerce.StatusShipped)}
	if err := repo.UpdateShipmentStatus(context.Background(), shipmentID, commerce.StatusPending, commerce.StatusShipped, h); err == nil {
		t.Fatal("pending wallet shipment shipped without charging anyone")
	}
	if payer.debits[shipmentID] != 0 || walletPaidAtSet(t, db, shipmentID) {
		t.Fatal("refused move left a charge behind")
	}
}

func insertWalletEdgeOrder(t *testing.T, db *database.DB, goods money.Amount) (orderID, shipmentID int64) {
	t.Helper()
	n := cancelRaceSeq.Add(1)
	err := db.InTx(database.AsSystem(context.Background()), func(txCtx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(txCtx, `INSERT INTO commerce.orders (order_number,customer_id,organization_id,status,payment_method,payment_status) VALUES ($1,$2,$3,'pending','wallet','pending') RETURNING id`,
			fmt.Sprintf("h3-edge-%d", n), testCommerceUserID, testCommerceCustID).Scan(&orderID); err != nil {
			return err
		}
		return tx.QueryRow(txCtx, `INSERT INTO commerce.order_shipments (order_id,organization_id,shipment_number,status,subtotal,total_amount) VALUES ($1,$2,$3,'pending',$4,$4) RETURNING id`,
			orderID, testCommerceVendorID, fmt.Sprintf("h3-edge-%d-1", n), goods).Scan(&shipmentID)
	})
	if err != nil {
		t.Fatal(err)
	}
	return orderID, shipmentID
}

func walletPaidAtSet(t *testing.T, db *database.DB, shipmentID int64) bool {
	t.Helper()
	var paid bool
	err := db.InReadTx(database.AsSystem(context.Background()), func(txCtx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(txCtx, `SELECT wallet_paid_at IS NOT NULL FROM commerce.order_shipments WHERE id=$1`, shipmentID).Scan(&paid)
	})
	if err != nil {
		t.Fatal(err)
	}
	return paid
}
