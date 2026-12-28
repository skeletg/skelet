package promotion

import (
	"encoding/json"
	"reflect"
)

// The schema keywords a type uses to say a parameter is a money amount. One marker serves both sides: the dashboard draws the
// property as a currency input, and HoldsMoney reads it to decide whether a rule needs a channel
const (
	widgetMoney           = "money"
	widgetNestedCondition = "nested-condition"
)

// The slice of a params schema the walk reads: which properties are amounts, and which hold a condition of their own
type moneySchema struct {
	Properties map[string]moneyProperty `json:"properties"`
}

type moneyProperty struct {
	Widget string `json:"x-widget"`
	// Sibling values that must all match for the property to be an amount - core.bogo's value is cents only when get_kind is "fixed"
	MoneyWhen map[string]json.RawMessage `json:"x-money-when"`
	Items     *moneyProperty             `json:"items"`
}

// HoldsMoney says whether a rule's conditions or actions carry a money amount: a parameter its type's schema marks
// "x-widget": "money", with a value other than zero, at the top level or in a condition nested inside another type's parameters
// (all_of, any_of, not, and the condition a matching action or a buy-one-get-one targets).
//
// An amount is a number in one currency, so a rule holding one has to belong to a channel. The type says so in the schema it
// already publishes - a plugin marks its own and is held to the same rule, and a type that marks nothing, or that this build
// does not know, holds none
func HoldsMoney(reg *Registry, conds []Condition, actions []Action) bool {
	if reg == nil {
		reg = DefaultRegistry
	}
	for _, c := range conds {
		if conditionHoldsMoney(reg, c.Type, c.Params) {
			return true
		}
	}
	for _, a := range actions {
		if impl, ok := reg.LookupAction(a.Type); ok && paramsHoldMoney(reg, impl.ParamsSchema(), a.Params) {
			return true
		}
	}
	return false
}

func conditionHoldsMoney(reg *Registry, slug string, params json.RawMessage) bool {
	impl, ok := reg.LookupCondition(slug)
	return ok && paramsHoldMoney(reg, impl.ParamsSchema(), params)
}

func paramsHoldMoney(reg *Registry, schema, params json.RawMessage) bool {
	var s moneySchema
	var values map[string]json.RawMessage
	if json.Unmarshal(schema, &s) != nil || json.Unmarshal(params, &values) != nil {
		return false
	}
	for name, prop := range s.Properties {
		raw, ok := values[name]
		if !ok {
			continue
		}
		switch {
		case prop.Widget == widgetMoney:
			if moneyWhenHolds(prop.MoneyWhen, values) && nonZero(raw) {
				return true
			}
		case prop.Widget == widgetNestedCondition:
			if nestedHoldsMoney(reg, raw) {
				return true
			}
		case prop.Items != nil && prop.Items.Widget == widgetNestedCondition:
			var children []json.RawMessage
			if json.Unmarshal(raw, &children) != nil {
				continue
			}
			for _, child := range children {
				if nestedHoldsMoney(reg, child) {
					return true
				}
			}
		}
	}
	return false
}

// A nested condition is {type, params}, read by its own type's schema
func nestedHoldsMoney(reg *Registry, raw json.RawMessage) bool {
	var child childCondition
	return json.Unmarshal(raw, &child) == nil && conditionHoldsMoney(reg, child.Type, child.Params)
}

// An amount of nothing is nothing in every currency
func nonZero(raw json.RawMessage) bool {
	var n float64
	return json.Unmarshal(raw, &n) == nil && n != 0
}

func moneyWhenHolds(when, values map[string]json.RawMessage) bool {
	for sibling, want := range when {
		got, ok := values[sibling]
		if !ok || !sameJSON(got, want) {
			return false
		}
	}
	return true
}

// Whether two JSON texts say the same thing, whatever their spacing or key order
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
