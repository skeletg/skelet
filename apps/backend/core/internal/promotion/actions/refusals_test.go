package actions_test

import (
	"encoding/json"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion/actions"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion/conditions"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Whatever a built-in condition or action finds wrong with the params an admin saved is the admin's to correct: no type may answer a server fault for it, whether the JSON does not parse, a field has the wrong type, or the values are out of range
func TestEveryBuiltInTypeRefusesBadParamsAsInput(t *testing.T) {
	r := promotion.NewRegistry()
	conditions.Register(r)
	actions.Register(r)

	type validator interface {
		Slug() string
		ValidateParams(json.RawMessage) error
	}
	var all []validator
	for _, c := range r.AllConditions() {
		all = append(all, c)
	}
	for _, a := range r.AllActions() {
		all = append(all, a)
	}
	if len(all) < 15 {
		t.Fatalf("only %d built-in types registered - the registry is not the one wiring builds", len(all))
	}

	bad := []string{
		`{not json}`,
		`"a string where an object goes"`,
		`[1,2,3]`,
		`{"bps":"ten","cents":"ten","max_cents":"ten","min":"one","max":"one","min_cents":"one","qty":"one","buy_qty":"one","skus":"one","slugs":"one","codes":"one","kinds":"one","values":7,"conditions":"one","days":"mon","hours":"nine","category_ids":"one","group_slugs":"one","product_skus":"one","condition":"one","target_condition":"one","product_sku":7,"attribute":7,"cents_per_unit":"one","max_picks":"one","max_qty":"one","provider":7}`,
		`{}`,
		`{"bps":-1,"cents":-1,"max_cents":-1,"min":-1,"max":-2,"min_cents":-1,"qty":-1,"buy_qty":-1,"get_qty":-1,"cents_per_unit":-1,"max_picks":-1,"max_qty":-1,"days":[9],"hours":[[30,40]],"codes":["USA"],"kinds":["nonsense"],"category_ids":["not-a-uuid"],"conditions":[{"type":"no_such_type"}],"condition":{"type":"no_such_type"},"target_condition":{"type":"no_such_type"}}`,
	}
	refused := 0
	for _, v := range all {
		for _, raw := range bad {
			err := v.ValidateParams(json.RawMessage(raw))
			if err == nil {
				continue // an empty object is a valid "no bounds" for some types
			}
			refused++
			if apperr.ClassOf(err) != apperr.ClassValidation {
				t.Errorf("%s refused %s with %s/%v: %v", v.Slug(), raw, apperr.CodeOf(err), apperr.ClassOf(err), err)
			}
		}
	}
	if refused < len(all)*3 {
		t.Errorf("only %d refusals across %d types - the bad params above are not exercising the validators", refused, len(all))
	}
}
