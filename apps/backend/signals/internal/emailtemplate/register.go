package emailtemplate

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(errScriptedOutput, "EMAIL_SCRIPT_OUTPUT_TOO_LARGE", apperr.ClassValidation)
	apperr.RegisterSentinel(errNoCapture, "EMAIL_SCRIPT_NO_CAPTURE", apperr.ClassValidation)
	apperr.RegisterSentinel(errRenderPanicked, "EMAIL_SCRIPT_RENDER_FAILED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTranslationLocale, "EMAIL_TRANSLATION_LOCALE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTranslationEmpty, "EMAIL_TRANSLATION_EMPTY", apperr.ClassValidation)
}
