package promotion

import "strings"

// Why a code applied to a cart no longer discounts it. A storefront words these in the page's language, so they are codes rather
// than sentences, and the set only grows - a storefront has a general line for one it doesn't know. The cart row stores the code
const (
	InvalidUnavailable       = "UNAVAILABLE"         // the rule or the code was switched off or removed
	InvalidExpired           = "EXPIRED"             // the rule's or the code's window closed
	InvalidUsageLimitReached = "USAGE_LIMIT_REACHED" // the rule or the code has been used as often as it may be
	InvalidEmailRestricted   = "EMAIL_RESTRICTED"    // the code is reserved for another email address
	InvalidNotQualifying     = "NOT_QUALIFYING"      // the cart no longer meets the rule's conditions
)

// What each code was before it was a code: the English sentence core wrote into the cart row and the storefront printed as it came.
// Still what the deprecated invalidatedReason carries
var invalidReasonText = map[string]string{
	InvalidUnavailable:       "no longer available",
	InvalidExpired:           "expired",
	InvalidUsageLimitReached: "usage limit reached",
	InvalidEmailRestricted:   "reserved for a different email address",
	InvalidNotQualifying:     "cart no longer qualifies",
}

// InvalidReasonText is the English sentence a code stands for, and "" for no code
func InvalidReasonText(code string) string { return invalidReasonText[code] }

// InvalidCodeOf is the code a stored reason stands for. A cart row written before the codes holds one of the five sentences, and
// no migration rewrites it. Anything else that isn't empty reads as UNAVAILABLE - the row says the code is dead, if not why
func InvalidCodeOf(stored string) string {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return ""
	}
	if _, ok := invalidReasonText[stored]; ok {
		return stored
	}
	for code, sentence := range invalidReasonText {
		if strings.EqualFold(sentence, stored) {
			return code
		}
	}
	return InvalidUnavailable
}
