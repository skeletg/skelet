package modelconv

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestJSONValueIsTheStoredValueOrNil(t *testing.T) {
	for raw, want := range map[string]any{
		``:                         nil,
		`null`:                     nil,
		`"plain"`:                  "plain",
		`{"type":"doc","n":[1,2]}`: map[string]any{"type": "doc", "n": []any{float64(1), float64(2)}},
		`[]`:                       []any{},
	} {
		if got := JSONValue(json.RawMessage(raw)); !reflect.DeepEqual(got, want) {
			t.Errorf("JSONValue(%s) = %#v, want %#v", raw, got, want)
		}
	}
}
