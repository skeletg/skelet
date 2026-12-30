package tax_test

import (
	"encoding/json"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/tax"
	"github.com/skeletg/skelet/apps/backend/core/internal/tax/conditions"
	"github.com/skeletg/skelet/apps/backend/core/internal/tax/effects"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestAVATIDThatCannotBeOneIsInput(t *testing.T) {
	for _, id := range []string{"X", "US123456789", "DE!!"} {
		_, _, err := tax.NormalizeVATID(id)
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%q answered %s/%v (%v)", id, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}

// Whatever a tax rule's condition or effect finds wrong with the params an admin saved is the admin's to correct - an unknown type, JSON that does not parse, a field of the wrong type, a value out of range
func TestEveryTaxRuleTypeRefusesBadParamsAsInput(t *testing.T) {
	r := tax.NewRegistry()
	conditions.Register(r)
	effects.Register(r)
	if err := r.ValidateCondition("no_such_condition", nil); apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("an unknown condition type answered %v (%v)", apperr.ClassOf(err), err)
	}
	if err := r.ValidateEffect("no_such_effect", nil); apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("an unknown effect type answered %v (%v)", apperr.ClassOf(err), err)
	}
	bad := []string{`{not json}`, `"a string"`, `{"bps":"ten","codes":"one","slugs":7,"classes":7,"countries":7}`, `{"bps":-1}`, `{"bps":999999999}`}
	refused := 0
	check := func(kind, slug string, validate func(string, json.RawMessage) error) {
		for _, raw := range bad {
			err := validate(slug, json.RawMessage(raw))
			if err == nil {
				continue
			}
			refused++
			if apperr.ClassOf(err) != apperr.ClassValidation {
				t.Errorf("%s %s refused %s with %s/%v: %v", kind, slug, raw, apperr.CodeOf(err), apperr.ClassOf(err), err)
			}
		}
	}
	for _, d := range r.AllConditions() {
		check("condition", d.Slug, r.ValidateCondition)
	}
	for _, d := range r.AllEffects() {
		check("effect", d.Slug, r.ValidateEffect)
	}
	if n := len(r.AllConditions()) + len(r.AllEffects()); n == 0 || refused < n*2 {
		t.Errorf("%d refusals across %d types - the bad params are not exercising the validators", refused, n)
	}
}
