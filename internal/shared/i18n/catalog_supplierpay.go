package i18n

// Strings of the Stryve supplier-payment feature (specs/003). Every user-facing
// text is bilingual. Keys: supplierpay.err.* (errors, named by apperr code),
// supplierpay.change.* (alerts about a change of payout account) and
// supplierpay.ui.* (the supplier's settings page).
func loadSupplierPayKeys(e *engine) {
	loadSupplierPayBuyerKeys(e)
	loadSupplierPayAdminKeys(e)
	const errNS, chNS, uiNS = "supplierpay.err", "supplierpay.change", "supplierpay.ui"

	// --- errors -------------------------------------------------------------
	addKey(e, "supplierpay.err.connection.not_found", errNS, "لا يوجد ربط مع Stryve بعد.", "Stryve is not connected yet.", "Supplier pay error")
	addKey(e, "supplierpay.err.step_up_password", errNS, "كلمة المرور غير صحيحة.", "The password is not correct.", "Supplier pay error")
	addKey(e, "supplierpay.err.step_up_code", errNS, "رمز التحقق مطلوب أو غير صحيح.", "The verification code is missing or not correct.", "Supplier pay error")
	addKey(e, "supplierpay.err.step_up_locked", errNS, "محاولات تأكيد فاشلة كثيرة. أعد المحاولة بعد 15 دقيقة.", "Too many failed confirmations. Try again in 15 minutes.", "Supplier pay error")
	addKey(e, "supplierpay.err.attempts_limited", errNS, "محاولات ربط كثيرة. أعد المحاولة بعد دقائق.", "Too many connection attempts. Try again in a few minutes.", "Supplier pay error")
	addKey(e, "supplierpay.err.field_required", errNS, "معرف العميل وسر العميل والمفتاح السري (Secret Key) كلها مطلوبة.", "Client ID, Client Secret and Secret Key are all required.", "Supplier pay error")
	addKey(e, "supplierpay.err.field_too_long", errNS, "إحدى البيانات أطول من 256 حرفاً.", "A credential is longer than 256 characters.", "Supplier pay error")
	addKey(e, "supplierpay.err.signature_rejected", errNS, "رفضت Stryve التوقيع. تحقق من المفتاح السري (Secret Key). لم يُحفظ شيء.", "Stryve rejected the signature. Check the Secret Key. Nothing was saved.", "Supplier pay error")
	addKey(e, "supplierpay.err.credentials_rejected", errNS, "رفضت Stryve معرف العميل أو سر العميل. لم يُحفظ شيء.", "Stryve rejected the client ID or client secret. Nothing was saved.", "Supplier pay error")
	addKey(e, "supplierpay.err.unexpected_response", errNS, "ردّت Stryve بشكل لا يمكننا الوثوق به. لم يُحفظ شيء.", "Stryve answered in a way we cannot trust. Nothing was saved.", "Supplier pay error")
	addKey(e, "supplierpay.err.probe_unavailable", errNS, "تعذر الوصول إلى Stryve للتحقق من الحساب. حاول لاحقاً. لم يُحفظ شيء.", "Stryve could not be reached to verify the account. Try again later. Nothing was saved.", "Supplier pay error")
	addKey(e, "supplierpay.err.already_connected", errNS, "ربط Stryve موجود بالفعل. استخدم الاستبدال لتغيير الحساب.", "Stryve is already connected. Use replace to change the account.", "Supplier pay error")
	addKey(e, "supplierpay.err.not_connected", errNS, "ربط Stryve غير موجود.", "Stryve is not connected.", "Supplier pay error")
	addKey(e, "supplierpay.err.pending_exists", errNS, "هناك استبدال ينتظر التفعيل. ألغه أولاً.", "A replacement is already waiting. Cancel it first.", "Supplier pay error")
	addKey(e, "supplierpay.err.no_pending", errNS, "لا يوجد استبدال منتظر.", "There is no replacement waiting.", "Supplier pay error")
	addKey(e, "supplierpay.err.suspended", errNS, "أوقفت إدارة المنصة هذا الربط مؤقتاً.", "This connection is suspended by the platform.", "Supplier pay error")
	addKey(e, "supplierpay.err.open_invoices", errNS, "توجد فواتير Stryve غير مدفوعة. ألغها أولاً أو اختر إلغاءها مع الفصل.", "Unpaid Stryve invoices are still open. Cancel them first, or choose to cancel them while disconnecting.", "Supplier pay error")
	addKey(e, "supplierpay.err.connection_changed", errNS, "تغير الربط أثناء التعديل. أعد تحميل الصفحة وحاول مرة أخرى.", "The connection changed while you were editing. Reload and try again.", "Supplier pay error")
	addKey(e, "supplierpay.err.bad_status", errNS, "الحالة يجب أن تكون نشط أو متوقف.", "The status must be active or off.", "Supplier pay error")
	addKey(e, "supplierpay.err.not_available", errNS, "الدفع عبر Stryve غير متاح حالياً.", "Paying with Stryve is not available right now.", "Supplier pay error")
	addKey(e, "supplierpay.err.generic", errNS, "تعذر إتمام العملية. حاول مرة أخرى.", "The action could not be completed. Please try again.", "Supplier pay error")

	// --- alerts: what changed (used inside notifications and emails) ---------
	addKey(e, "supplierpay.change.connected", chNS, "تم ربط حساب Stryve الخاص بالمنشأة.", "A Stryve account was connected for your company.", "Supplier pay alert")
	addKey(e, "supplierpay.change.replace_requested", chNS, "طُلب استبدال حساب Stryve الخاص بالمنشأة.", "A replacement of your company's Stryve account was requested.", "Supplier pay alert")
	addKey(e, "supplierpay.change.pending_cancelled", chNS, "أُلغي طلب استبدال حساب Stryve.", "The Stryve account replacement was cancelled.", "Supplier pay alert")
	addKey(e, "supplierpay.change.pending_applied", chNS, "سرى استبدال حساب Stryve وأصبح الحساب الجديد هو المستخدم للفواتير الجديدة.", "The Stryve account replacement took effect: new invoices now use the new account.", "Supplier pay alert")
	addKey(e, "supplierpay.change.disconnected", chNS, "فُصل حساب Stryve عن المنشأة.", "Your company's Stryve account was disconnected.", "Supplier pay alert")
	addKey(e, "supplierpay.change.switched_on", chNS, "تم تشغيل الدفع عبر Stryve للمنشأة.", "Paying with Stryve was switched on for your company.", "Supplier pay alert")
	addKey(e, "supplierpay.change.switched_off", chNS, "تم إيقاف الدفع عبر Stryve للمنشأة.", "Paying with Stryve was switched off for your company.", "Supplier pay alert")
	addKey(e, "supplierpay.change.effective_at", chNS, "يسري الاستبدال في %s، وحتى ذلك الوقت تستخدم الفواتير الجديدة الحساب الحالي.", "The replacement takes effect at %s; until then new invoices use the current account.", "Supplier pay alert")

	// --- the supplier's settings page ----------------------------------------
	addKey(e, "supplierpay.ui.title", uiNS, "حساب الدفع Stryve", "Stryve payment account", "Supplier pay page")
	addKey(e, "supplierpay.ui.intro", uiNS, "يدفع لك المشتري مباشرة من حسابه في Stryve إلى حسابك. دواء 24 لا تحتفظ بأي أموال.", "Your buyers pay you directly from their Stryve account to yours. Dawa24 never holds the money.", "Supplier pay page")
	addKey(e, "supplierpay.ui.not_available", uiNS, "الدفع عبر Stryve غير متاح حالياً على المنصة. تظل الفواتير المفتوحة تعمل.", "Paying with Stryve is not available on the platform right now. Open invoices keep working.", "Supplier pay page")
	addKey(e, "supplierpay.ui.status", uiNS, "الحالة", "Status", "Supplier pay page")
	addKey(e, "supplierpay.ui.status.not_connected", uiNS, "غير مربوط", "Not connected", "Supplier pay page")
	addKey(e, "supplierpay.ui.status.active", uiNS, "مربوط ويعمل", "Connected and on", "Supplier pay page")
	addKey(e, "supplierpay.ui.status.off", uiNS, "مربوط ومتوقف", "Connected but switched off", "Supplier pay page")
	addKey(e, "supplierpay.ui.status.disconnected", uiNS, "مفصول", "Disconnected", "Supplier pay page")
	addKey(e, "supplierpay.ui.status.suspended", uiNS, "موقوف من الإدارة", "Suspended by the platform", "Supplier pay page")
	addKey(e, "supplierpay.ui.account", uiNS, "الحساب المربوط", "Connected account", "Supplier pay page")
	addKey(e, "supplierpay.ui.account_hint", uiNS, "ينتهي معرف العميل بـ", "Client ID ends with", "Supplier pay page")
	addKey(e, "supplierpay.ui.connected_at", uiNS, "تاريخ الربط", "Connected on", "Supplier pay page")
	addKey(e, "supplierpay.ui.last_ok", uiNS, "آخر اتصال ناجح", "Last successful call", "Supplier pay page")
	addKey(e, "supplierpay.ui.last_error", uiNS, "آخر مشكلة", "Last problem", "Supplier pay page")
	addKey(e, "supplierpay.ui.open_invoices", uiNS, "فواتير غير مدفوعة مفتوحة", "Open unpaid invoices", "Supplier pay page")
	addKey(e, "supplierpay.ui.never", uiNS, "لم يحدث بعد", "Not yet", "Supplier pay page")
	addKey(e, "supplierpay.ui.problem.signature_rejected", uiNS, "رفضت Stryve التوقيع", "Stryve rejected the signature", "Supplier pay page")
	addKey(e, "supplierpay.ui.problem.credentials_rejected", uiNS, "رفضت Stryve بيانات الاعتماد", "Stryve rejected the credentials", "Supplier pay page")
	addKey(e, "supplierpay.ui.problem.stryve_unavailable", uiNS, "Stryve غير متاحة مؤقتاً", "Stryve is temporarily unavailable", "Supplier pay page")
	addKey(e, "supplierpay.ui.problem.rate_limited", uiNS, "تجاوز حد الطلبات لدى Stryve", "Stryve request limit reached", "Supplier pay page")
	addKey(e, "supplierpay.ui.problem.unexpected_response", uiNS, "رد غير متوقع من Stryve", "Unexpected answer from Stryve", "Supplier pay page")
	addKey(e, "supplierpay.ui.problem.other", uiNS, "مشكلة في الاتصال بـ Stryve", "A problem calling Stryve", "Supplier pay page")

	addKey(e, "supplierpay.ui.suspended_title", uiNS, "أوقفت إدارة المنصة هذا الربط", "The platform suspended this connection", "Supplier pay page")
	addKey(e, "supplierpay.ui.suspended_body", uiNS, "لا تُنشأ فواتير جديدة ولا يمكن تغيير الحساب حتى يُرفع الإيقاف. السبب:", "No new invoices are created and the account cannot be changed until the suspension is lifted. Reason:", "Supplier pay page")

	addKey(e, "supplierpay.ui.pending_title", uiNS, "استبدال الحساب بانتظار التفعيل", "Account replacement waiting", "Supplier pay page")
	addKey(e, "supplierpay.ui.pending_body", uiNS, "حساب جديد ينتهي معرفه بـ %s سيسري في %s. حتى ذلك الوقت تستخدم الفواتير الجديدة الحساب الحالي.", "A new account whose client ID ends with %s takes effect at %s. Until then new invoices use the current account.", "Supplier pay page")
	addKey(e, "supplierpay.ui.pending_cancel", uiNS, "إلغاء الاستبدال", "Cancel the replacement", "Supplier pay page")

	addKey(e, "supplierpay.ui.connect_title", uiNS, "ربط حساب Stryve", "Connect your Stryve account", "Supplier pay page")
	addKey(e, "supplierpay.ui.replace_title", uiNS, "استبدال حساب Stryve", "Replace your Stryve account", "Supplier pay page")
	addKey(e, "supplierpay.ui.replace_hold", uiNS, "يسري الحساب الجديد بعد 24 ساعة، وننبه كل مديري المنشأة بالتطبيق والبريد.", "The new account takes effect after 24 hours, and we alert every manager of your company in the app and by email.", "Supplier pay page")
	addKey(e, "supplierpay.ui.write_only", uiNS, "لا تُعرض البيانات المحفوظة أبداً. اكتبها كاملة عند كل ربط.", "Saved values are never shown. Enter them in full each time.", "Supplier pay page")
	addKey(e, "supplierpay.ui.client_id", uiNS, "معرف العميل (Client ID)", "Client ID", "Supplier pay page")
	addKey(e, "supplierpay.ui.client_secret", uiNS, "سر العميل (Client secret)", "Client secret", "Supplier pay page")
	addKey(e, "supplierpay.ui.signing_key", uiNS, "المفتاح السري (Secret Key)", "Secret Key / المفتاح السري", "Supplier pay page")
	addKey(e, "supplierpay.ui.current_password", uiNS, "كلمة المرور الحالية", "Current password", "Supplier pay page")
	addKey(e, "supplierpay.ui.totp_code", uiNS, "رمز التحقق بخطوتين", "Two-step verification code", "Supplier pay page")
	addKey(e, "supplierpay.ui.stepup_hint", uiNS, "تغيير حساب الدفع يحدد أين تصل أموالك، لذلك نطلب تأكيد هويتك.", "Changing the payment account decides where your money goes, so we ask you to confirm it is you.", "Supplier pay page")
	addKey(e, "supplierpay.ui.test_note", uiNS, "نختبر البيانات مع Stryve قبل الحفظ، ولا نحفظ شيئاً إذا فشل الاختبار.", "We test the details with Stryve before saving, and save nothing if the test fails.", "Supplier pay page")
	addKey(e, "supplierpay.ui.connect_submit", uiNS, "اختبار وحفظ الربط", "Test and save", "Supplier pay page")
	addKey(e, "supplierpay.ui.replace_submit", uiNS, "اختبار وطلب الاستبدال", "Test and request replacement", "Supplier pay page")

	addKey(e, "supplierpay.ui.switch_off", uiNS, "إيقاف الدفع عبر Stryve", "Switch Stryve off", "Supplier pay page")
	addKey(e, "supplierpay.ui.switch_on", uiNS, "تشغيل الدفع عبر Stryve", "Switch Stryve on", "Supplier pay page")
	addKey(e, "supplierpay.ui.switch_help", uiNS, "الإيقاف يمنع طلبات جديدة بـ Stryve فقط، وتبقى الفواتير الموجودة تعمل.", "Switching off only stops new Stryve orders; existing invoices keep working.", "Supplier pay page")

	addKey(e, "supplierpay.ui.disconnect_title", uiNS, "فصل حساب Stryve", "Disconnect your Stryve account", "Supplier pay page")
	addKey(e, "supplierpay.ui.disconnect_help", uiNS, "بعد الفصل لا يستطيع المشترون الدفع إليك عبر Stryve، وتُحذف بيانات الاعتماد المحفوظة.", "After disconnecting, buyers cannot pay you with Stryve and the saved credentials are destroyed.", "Supplier pay page")
	addKey(e, "supplierpay.ui.cancel_unpaid", uiNS, "ألغِ أيضاً فواتير Stryve غير المدفوعة", "Also cancel my unpaid Stryve invoices", "Supplier pay page")
	addKey(e, "supplierpay.ui.disconnect_confirm", uiNS, "أفهم أن هذا الإجراء يوقف الدفع عبر Stryve", "I understand this stops payments through Stryve", "Supplier pay page")
	addKey(e, "supplierpay.ui.disconnect_submit", uiNS, "فصل الحساب", "Disconnect", "Supplier pay page")

	addKey(e, "supplierpay.ui.flash.connected", uiNS, "تم ربط حساب Stryve وحفظه.", "Stryve was connected and saved.", "Supplier pay flash")
	addKey(e, "supplierpay.ui.flash.replace_requested", uiNS, "تم طلب استبدال الحساب، وسيسري في %s.", "The replacement was requested and takes effect at %s.", "Supplier pay flash")
	addKey(e, "supplierpay.ui.flash.pending_cancelled", uiNS, "أُلغي طلب الاستبدال.", "The replacement was cancelled.", "Supplier pay flash")
	addKey(e, "supplierpay.ui.flash.switched_on", uiNS, "تم تشغيل الدفع عبر Stryve.", "Stryve was switched on.", "Supplier pay flash")
	addKey(e, "supplierpay.ui.flash.switched_off", uiNS, "تم إيقاف الدفع عبر Stryve.", "Stryve was switched off.", "Supplier pay flash")
	addKey(e, "supplierpay.ui.flash.disconnected", uiNS, "تم فصل حساب Stryve.", "Stryve was disconnected.", "Supplier pay flash")
	addKey(e, "supplierpay.ui.confirm_required", uiNS, "يجب تأكيد الفصل بتحديد خانة الموافقة.", "Tick the confirmation box to disconnect.", "Supplier pay flash")
}
