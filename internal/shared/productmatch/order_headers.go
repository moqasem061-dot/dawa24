package productmatch

import (
	"strings"

	"github.com/moqasem061-dot/dawa24/internal/shared/sheet"
)

// Order-list vocabulary.
//
// The shared synonym table is written for stock files, where "الكمية المطلوبة"
// and "order qty" name a supplier's minimum order and must not be read as the
// quantity on hand — so the quantity spec blocks "طلب" and "order". In a
// pharmacy's shopping list (OrderFields) the same words are the quantity being
// ordered, and blocking them left the column unmapped: the run then ordered the
// default quantity of every line. These phrases apply only when the field set
// is OrderFields, so the stock importers keep their rule.
var orderQuantityPhrases = fold([]string{
	"الكمية المطلوبة", "الكميه المطلوبه", "الكمية المطلوب", "كمية الطلب", "كميه الطلب",
	"المطلوب", "الطلب", "الطلبية", "طلبية", "الكمية المراد طلبها", "الكمية للطلب",
	"عدد العلب", "العلب", "علب", "عدد العبوات", "العبوات", "عدد", "العدد المطلوب",
	"كمية الشراء", "كمية الشراء المطلوبة", "الكمية المقترحة", "كمية مقترحة", "النواقص",
	"order qty", "order quantity", "ordered qty", "ordered quantity", "requested qty",
	"requested quantity", "req qty", "qty ordered", "qty to order", "purchase qty",
	"purchase quantity", "suggested qty", "suggested order", "reorder qty", "boxes",
	"packs", "units", "pcs", "pieces",
})

// orderNamePhrases and orderCodePhrases widen the identity columns for the
// headers ERP and pharmacy-system exports use.
var orderNamePhrases = fold([]string{
	"اسم الصنف عربي", "الاسم العربي", "اسم عربي", "الصنف المطلوب", "اسم الدواء التجاري",
	"البيان", "بيان", "drug", "drug name", "medicine name", "item", "items", "article",
	"article name", "material", "material description", "product description",
})

var orderCodePhrases = fold([]string{
	"كود الدواء", "رقم الدواء", "كود داخلي", "الكود الداخلي", "item number", "item #",
	"part no", "part number", "internal code", "erp code", "system code",
})

func fold(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if k := sheet.NormalizeKey(s); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// orderContextEvidence adjusts one header's evidence for a shopping list. It
// only ever raises a field's evidence or lifts a block the stock vocabulary
// placed on quantity; it never lowers anything.
func orderContextEvidence(header string, evidence map[Field]HeaderEvidence) map[Field]HeaderEvidence {
	key := sheet.NormalizeKey(header)
	if key == "" {
		return evidence
	}
	raise := func(f Field, phrases []string, allowPartial bool) {
		best := 0
		for _, p := range phrases {
			switch {
			case key == p:
				best = scoreExact
			case allowPartial && strings.Contains(key, p):
				if v := scoreStrong + len([]rune(p)); v > best && best < scoreExact {
					best = v
				}
			}
		}
		if best == 0 {
			return
		}
		cur := evidence[f]
		if cur.Blocked || best > cur.Score {
			evidence[f] = HeaderEvidence{Score: best}
		}
	}
	// A price or a date column is never a quantity, whatever else it says.
	if !containsAny(key, fold([]string{"سعر", "price", "خصم", "discount", "تاريخ", "date", "قيمه", "value", "total", "اجمالي"})) {
		raise(FieldQuantity, orderQuantityPhrases, true)
	}
	if !containsAny(key, fold([]string{"كود", "code", "باركود", "barcode", "سعر", "price", "كميه", "qty", "quantity"})) {
		raise(FieldName, orderNamePhrases, false)
	}
	if !containsAny(key, fold([]string{"باركود", "barcode", "ean", "gtin"})) {
		raise(FieldSKU, orderCodePhrases, false)
	}
	return evidence
}

func containsAny(key string, parts []string) bool {
	for _, p := range parts {
		if strings.Contains(key, p) {
			return true
		}
	}
	return false
}
