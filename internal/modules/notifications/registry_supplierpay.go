package notifications

// Events of the Stryve supplier-payment flow (specs/003). Their bodies carry
// order and shipment numbers and amounts only: never a link to Stryve (the Pay
// button lives on Dawa24's own page), a credential or a mobile number.
//
// connection_changed is the alert about a change of where a supplier is paid.
// It names the change in both languages through {change_ar}/{change_en} so one
// shared set of variables renders correctly in either language.
const (
	EventSupplierPayPaymentOpened     EventKey = "supplierpay.payment_opened"
	EventSupplierPayPaid              EventKey = "supplierpay.paid"
	EventSupplierPayInvoiceCancelled  EventKey = "supplierpay.invoice_cancelled"
	EventSupplierPayRefundDue         EventKey = "supplierpay.refund_due"
	EventSupplierPayRefunded          EventKey = "supplierpay.refunded"
	EventSupplierPayConnectionChanged EventKey = "supplierpay.connection_changed"
	EventSupplierPayConnectionFailing EventKey = "supplierpay.connection_failing"
	EventSupplierPayRefundDisputed    EventKey = "supplierpay.refund_disputed"
)

func init() {
	registerEvent(EventDefinition{Key: EventKey("supplierpay.amount_mismatch"), DefaultChannels: []Channel{ChannelInApp, ChannelEmail}, RequiredPermission: "platform.payment.stryve.manage", TitleAr: "مراجعة مبلغ فاتورة Stryve", TitleEn: "Review Stryve invoice amount", BodyAr: "إشارة دفع للشحنة {shipment_number} من الطلب {order_number} لا تطابق المبلغ المسجل {amount} ج.م. تأكيد السداد معلق لحين المراجعة.", BodyEn: "A payment signal for shipment {shipment_number} of order {order_number} differs from the recorded {amount} EGP. Settlement confirmation is blocked pending review."})
	registerEvent(EventDefinition{Key: EventKey("supplierpay.callback_changed"), DefaultChannels: []Channel{ChannelInApp, ChannelEmail}, RequiredPermission: "vendor.payment_integration.manage", TitleAr: "تغيير رد الاتصال لحساب Stryve", TitleEn: "Stryve callback changed", BodyAr: "تم إنشاء رابط رد اتصال Stryve أو استبداله أو إزالته. راجع إعدادات المدفوعات إن لم تطلب هذا التغيير.", BodyEn: "The Stryve callback URL was created, replaced or removed. Review payment settings if you did not request this change."})

	registerEvent(EventDefinition{
		Key:                EventSupplierPayPaymentOpened,
		DefaultChannels:    []Channel{ChannelInApp},
		RequiredPermission: "pharmacy.order.view",
		TitleAr:            "الدفع متاح للشحنة {shipment_number}",
		TitleEn:            "Payment is open for shipment {shipment_number}",
		BodyAr:             "قبل المورد الشحنة {shipment_number} من الطلب {order_number}. يمكنك الآن دفع {amount} ج.م عبر Stryve من صفحة الطلب.",
		BodyEn:             "The supplier accepted shipment {shipment_number} of order {order_number}. You can now pay {amount} EGP with Stryve from the order page.",
	})
	registerEvent(EventDefinition{
		Key:                EventSupplierPayPaid,
		DefaultChannels:    []Channel{ChannelInApp},
		RequiredPermission: "pharmacy.order.view",
		TitleAr:            "تم دفع الشحنة {shipment_number}",
		TitleEn:            "Shipment {shipment_number} is paid",
		BodyAr:             "تأكدنا من Stryve أن الشحنة {shipment_number} من الطلب {order_number} مدفوعة بمبلغ {amount} ج.م.",
		BodyEn:             "Stryve confirmed that shipment {shipment_number} of order {order_number} is paid ({amount} EGP).",
	})
	registerEvent(EventDefinition{
		Key:                EventSupplierPayInvoiceCancelled,
		DefaultChannels:    []Channel{ChannelInApp},
		RequiredPermission: "pharmacy.order.view",
		TitleAr:            "أُلغيت فاتورة الدفع للشحنة {shipment_number}",
		TitleEn:            "The payment invoice for shipment {shipment_number} was cancelled",
		BodyAr:             "أُلغيت فاتورة Stryve للشحنة {shipment_number} من الطلب {order_number}. لا يلزمك دفع شيء لها.",
		BodyEn:             "The Stryve invoice for shipment {shipment_number} of order {order_number} was cancelled. You do not need to pay it.",
	})
	registerEvent(EventDefinition{
		Key:                EventSupplierPayRefundDue,
		DefaultChannels:    []Channel{ChannelInApp},
		RequiredPermission: "pharmacy.order.view",
		TitleAr:            "مبلغ مستحق الاسترداد للشحنة {shipment_number}",
		TitleEn:            "A refund is due for shipment {shipment_number}",
		BodyAr:             "الشحنة {shipment_number} من الطلب {order_number} مدفوعة وتم إلغاؤها أو إرجاعها، والمبلغ المستحق {amount} ج.م يرده المورد إلى حسابك في Stryve.",
		BodyEn:             "Shipment {shipment_number} of order {order_number} was paid and then cancelled or returned. The supplier owes {amount} EGP back to your Stryve account.",
	})
	registerEvent(EventDefinition{
		Key:                EventSupplierPayRefunded,
		DefaultChannels:    []Channel{ChannelInApp},
		RequiredPermission: "pharmacy.order.view",
		TitleAr:            "تم رد المبلغ للشحنة {shipment_number}",
		TitleEn:            "Refund sent for shipment {shipment_number}",
		BodyAr:             "أعلن المورد أنه رد {amount} ج.م للشحنة {shipment_number} من الطلب {order_number}. أبلغنا إن لم يصل المبلغ.",
		BodyEn:             "The supplier reports sending back {amount} EGP for shipment {shipment_number} of order {order_number}. Tell us if it has not arrived.",
	})
	registerEvent(EventDefinition{
		Key:                EventSupplierPayConnectionChanged,
		DefaultChannels:    []Channel{ChannelInApp},
		RequiredPermission: "vendor.payment_integration.manage",
		TitleAr:            "تغيير في حساب الدفع Stryve",
		TitleEn:            "Change to your Stryve payment account",
		BodyAr:             "{change_ar} {detail_ar} إن لم تكن أنت من أجرى هذا التغيير فتواصل مع الدعم فوراً.",
		BodyEn:             "{change_en} {detail_en} If this was not you, contact support immediately.",
	})
	registerEvent(EventDefinition{
		Key:                EventSupplierPayConnectionFailing,
		DefaultChannels:    []Channel{ChannelInApp},
		RequiredPermission: "vendor.payment_integration.manage",
		TitleAr:            "مشكلة في ربط Stryve",
		TitleEn:            "Problem with your Stryve connection",
		BodyAr:             "تعذر إنشاء أو فحص فواتير Stryve لحسابك ({reason_ar}). تحقق من بيانات الربط في إعدادات الدفع.",
		BodyEn:             "Creating or checking Stryve invoices for your account is failing ({reason_en}). Check the connection details in the payment settings.",
	})
	registerEvent(EventDefinition{
		Key:                EventSupplierPayRefundDisputed,
		DefaultChannels:    []Channel{ChannelInApp},
		RequiredPermission: "platform.payment.stryve.manage",
		TitleAr:            "اعتراض على استرداد الشحنة {shipment_number}",
		TitleEn:            "Refund disputed for shipment {shipment_number}",
		BodyAr:             "أبلغ المشتري أن المبلغ المسترد ({amount} ج.م) للشحنة {shipment_number} لم يصله.",
		BodyEn:             "The buyer reports that the refund ({amount} EGP) for shipment {shipment_number} has not arrived.",
	})
}
