package companyreview

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// Same contract as the other register files: bare sentinels out of the service classify at the GraphQL edge instead of masking as INTERNAL
func init() {
	// The code the storefront API gives every operation that needs a channel and got none
	apperr.RegisterSentinel(ErrChannelRequired, "STORE_REQUIRED", apperr.ClassValidation)

	apperr.RegisterSentinel(ErrNotFound, "COMPANY_REVIEW_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrNotApproved, "COMPANY_REVIEW_NOT_APPROVED", apperr.ClassConflict)

	// who may write, not what they wrote - the storefront branches on these to hide the form, offer sign-in or say a purchase comes first
	apperr.RegisterSentinel(ErrDisabled, "COMPANY_REVIEWS_DISABLED", apperr.ClassForbidden)
	apperr.RegisterSentinel(ErrSignInRequired, "COMPANY_REVIEW_SIGN_IN_REQUIRED", apperr.ClassAuth)
	apperr.RegisterSentinel(ErrOrderNotEligible, "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE", apperr.ClassForbidden)
	apperr.RegisterSentinel(ErrPurchaseRequired, "COMPANY_REVIEW_PURCHASE_REQUIRED", apperr.ClassForbidden)

	apperr.RegisterSentinel(ErrRatingRequired, "COMPANY_REVIEW_RATING_REQUIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrAspectRequired, "COMPANY_REVIEW_ASPECT_REQUIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrUnknownAspect, "COMPANY_REVIEW_UNKNOWN_ASPECT", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrAspectLabelRequired, "COMPANY_REVIEW_ASPECT_LABEL_REQUIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTooManyAspects, "COMPANY_REVIEW_TOO_MANY_ASPECTS", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrFieldTooLong, "COMPANY_REVIEW_FIELD_TOO_LONG", apperr.ClassValidation)

	apperr.RegisterSentinel(ErrAspectInUse, "COMPANY_REVIEW_ASPECT_IN_USE", apperr.ClassConflict)
}
