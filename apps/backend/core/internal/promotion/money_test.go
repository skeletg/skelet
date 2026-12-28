package promotion_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// A money amount is a number in some currency, so a rule that holds one has to belong to a channel. Which parameters are amounts is
// said by the type's own schema - x-widget "money" - so a plugin's type is held to the same rule by marking its schema, and one that
// marks nothing holds none
func TestHoldsMoney(t *testing.T) {
	cond := func(slug, params string) promotion.Condition {
		return promotion.Condition{Type: slug, Params: json.RawMessage(params)}
	}
	act := func(slug, params string) promotion.Action {
		return promotion.Action{Type: slug, Params: json.RawMessage(params)}
	}
	spend := `{"type":"core.cart_subtotal_range","params":{"min_cents":5000}}`
	skus := `{"type":"core.cart_contains_sku","params":{"skus":["mug"]}}`

	for _, c := range []struct {
		name  string
		conds []promotion.Condition
		acts  []promotion.Action
		want  bool
	}{
		{"nothing at all", nil, nil, false},
		// The seven parameters
		{"fixed off the subtotal", nil, []promotion.Action{act("core.fixed_off_subtotal", `{"cents":1000}`)}, true},
		{"fixed off each matching unit", nil, []promotion.Action{act("core.fixed_off_matching_items", `{"cents_per_unit":200,"condition":`+skus+`}`)}, true},
		{"a cap on the total discount", nil, []promotion.Action{act("core.cap_total_discount", `{"max_cents":5000}`)}, true},
		{"a percentage capped at an amount", nil, []promotion.Action{act("core.percent_off_subtotal", `{"bps":1000,"max_cents":5000}`)}, true},
		{"a minimum subtotal", []promotion.Condition{cond("core.cart_subtotal_range", `{"min_cents":5000}`)}, nil, true},
		{"a maximum subtotal", []promotion.Condition{cond("core.cart_subtotal_range", `{"max_cents":9000}`)}, nil, true},
		{"buy one get one for a fixed amount off", nil, []promotion.Action{act("core.bogo", `{"buy_qty":1,"get_qty":1,"get_kind":"fixed","value":300,"target_condition":`+skus+`}`)}, true},
		// x-money-when: the same parameter is basis points for a percentage, and nothing at all for a free unit
		{"buy one get one at a percentage", nil, []promotion.Action{act("core.bogo", `{"buy_qty":1,"get_qty":1,"get_kind":"percent","value":5000,"target_condition":`+skus+`}`)}, false},
		{"buy one get one free", nil, []promotion.Action{act("core.bogo", `{"buy_qty":1,"get_qty":1,"get_kind":"free","target_condition":`+skus+`}`)}, false},
		// No amount, or an amount of nothing
		{"a plain percentage", nil, []promotion.Action{act("core.percent_off_subtotal", `{"bps":1000}`)}, false},
		{"a minimum of zero", []promotion.Condition{cond("core.cart_subtotal_range", `{"min_cents":0}`)}, nil, false},
		{"a product condition", []promotion.Condition{cond("core.cart_contains_sku", `{"skus":["mug"]}`)}, nil, false},
		// Nested
		{"inside all_of", []promotion.Condition{cond("core.all_of", `{"conditions":[`+skus+`,`+spend+`]}`)}, nil, true},
		{"inside any_of", []promotion.Condition{cond("core.any_of", `{"conditions":[`+spend+`]}`)}, nil, true},
		{"inside not", []promotion.Condition{cond("core.not", `{"condition":`+spend+`}`)}, nil, true},
		{"two levels down", []promotion.Condition{cond("core.all_of", `{"conditions":[{"type":"core.not","params":{"condition":`+spend+`}}]}`)}, nil, true},
		{"composites with no amount in them", []promotion.Condition{cond("core.all_of", `{"conditions":[`+skus+`,{"type":"core.not","params":{"condition":`+skus+`}}]}`)}, nil, false},
		{"in a matching action's condition", nil, []promotion.Action{act("core.percent_off_matching_items", `{"bps":1000,"condition":`+spend+`}`)}, true},
		{"in the condition a buy-one-get-one targets", nil, []promotion.Action{act("core.bogo", `{"buy_qty":1,"get_qty":1,"get_kind":"free","target_condition":`+spend+`}`)}, true},
		// What declares nothing holds nothing
		{"a type nobody registered", []promotion.Condition{cond("acme.loyalty_tier", `{"cents":1000}`)}, []promotion.Action{act("acme.cashback", `{"cents":1000}`)}, false},
		{"params that are not an object", []promotion.Condition{cond("core.cart_subtotal_range", `[1,2]`)}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := promotion.HoldsMoney(promotion.DefaultRegistry, c.conds, c.acts); got != c.want {
				t.Errorf("holds money = %v, want %v", got, c.want)
			}
		})
	}
}

// A plugin's type is held to the rule by its schema alone - no interface to implement, nothing in the SDK
func TestHoldsMoneyReadsAPluginsSchema(t *testing.T) {
	reg := promotion.NewRegistry()
	reg.RegisterCondition(schemaOnly{slug: "acme.spend_tier", schema: `{"type":"object","properties":{
		"floor": {"type":"integer","x-widget":"money"},
		"points": {"type":"integer"},
		"bonus": {"type":"integer","x-widget":"money","x-money-when":{"mode":"cash","stacked":true}}}}`})
	reg.RegisterCondition(schemaOnly{slug: "acme.unmarked", schema: `{"type":"object","properties":{"cents":{"type":"integer"}}}`})
	for _, c := range []struct {
		name, slug, params string
		want               bool
	}{
		{"a marked parameter", "acme.spend_tier", `{"floor":2500}`, true},
		{"an unmarked one beside it", "acme.spend_tier", `{"points":2500}`, false},
		{"every sibling the marker names must match", "acme.spend_tier", `{"bonus":100,"mode":"cash","stacked":true}`, true},
		{"one sibling off", "acme.spend_tier", `{"bonus":100,"mode":"cash","stacked":false}`, false},
		{"a sibling missing", "acme.spend_tier", `{"bonus":100,"mode":"cash"}`, false},
		{"a type that marks nothing", "acme.unmarked", `{"cents":2500}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			conds := []promotion.Condition{{Type: c.slug, Params: json.RawMessage(c.params)}}
			if got := promotion.HoldsMoney(reg, conds, nil); got != c.want {
				t.Errorf("holds money = %v, want %v", got, c.want)
			}
		})
	}
}

// A condition type that is its schema and nothing more
type schemaOnly struct{ slug, schema string }

func (s schemaOnly) Slug() string                         { return s.slug }
func (s schemaOnly) Label() string                        { return s.slug }
func (s schemaOnly) Description() string                  { return "" }
func (s schemaOnly) ParamsSchema() json.RawMessage        { return json.RawMessage(s.schema) }
func (s schemaOnly) ValidateParams(json.RawMessage) error { return nil }
func (s schemaOnly) Evaluate(context.Context, promotion.Environment, json.RawMessage) (bool, error) {
	return true, nil
}
