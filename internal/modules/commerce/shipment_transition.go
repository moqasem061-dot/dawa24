package commerce

type ShipmentTransition struct {
	OrderID, ShipmentID, ActorUserID int64
	Status                           OrderStatus
}
