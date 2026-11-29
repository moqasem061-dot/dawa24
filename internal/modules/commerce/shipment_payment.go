package commerce

func (s *OrderShipment) EffectivePaymentMethod(orderMethod string) string {
	if s.PaymentMethodOverride != nil {
		return *s.PaymentMethodOverride
	}
	return orderMethod
}
