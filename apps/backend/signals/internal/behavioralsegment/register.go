package behavioralsegment

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(ErrNotBehavioral, "SEGMENT_NOT_BEHAVIORAL", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrEmptyDefinition, "SEGMENT_DEFINITION_EMPTY", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidChannel, "SEGMENT_CHANNEL_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrUnknownKind, "SEGMENT_NODE_KIND_UNKNOWN", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrEmptyGroup, "SEGMENT_GROUP_EMPTY", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrNameRequired, "SEGMENT_NAME_REQUIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrOtherChannel, "SEGMENT_OTHER_CHANNEL", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrLifecycleWindows, "SEGMENT_LIFECYCLE_WINDOWS", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTooLarge, "SEGMENT_DEFINITION_TOO_LARGE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrBadCondition, "SEGMENT_CONDITION_INVALID", apperr.ClassValidation)
}
