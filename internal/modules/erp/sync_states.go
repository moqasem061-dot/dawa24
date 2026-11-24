package erp

// Item state filters accepted by GET /products/sync/{id}/items. "linked" is a
// grouped value: the items the sync matched to a Dawa24 product.
const StateLinked = "linked"

var syncItemStates = map[string]bool{
	"": true, "pending": true, "created": true, "updated": true,
	"unchanged": true, "needs_review": true, "failed": true, StateLinked: true,
}

// ValidSyncItemState reports whether state is an accepted `state` filter
// ("" means every state).
func ValidSyncItemState(state string) bool { return syncItemStates[state] }

// IsLinkedState is true for the item states that mean "linked to a product".
func IsLinkedState(state string) bool {
	return state == "created" || state == "updated" || state == "unchanged"
}

// StateMatches applies a `state` filter (including the grouped "linked") to
// one item state; repositories and fakes share it.
func StateMatches(filter, state string) bool {
	switch filter {
	case "":
		return true
	case StateLinked:
		return IsLinkedState(state)
	}
	return filter == state
}
