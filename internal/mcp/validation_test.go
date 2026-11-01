package mcp

import (
	"encoding/json"
	"testing"
)

func TestArgumentValidationRejectsNullAndNestedInvalidValues(t *testing.T) {
	schema := Object(map[string]any{
		"text":    map[string]any{"type": "string"},
		"enabled": map[string]any{"type": "boolean"},
		"steps": map[string]any{"type": "array", "minItems": 1, "maxItems": 2, "items": Object(map[string]any{
			"amount": map[string]any{"type": "integer", "minimum": -2, "maximum": 2},
			"button": map[string]any{"type": "string", "enum": []string{"left", "right"}},
		}, "amount")},
	}, "steps")
	for _, raw := range []string{
		`null`, `{}`, `[]`, `{"steps":null}`, `{"steps":[]}`,
		`{"steps":[null]}`, `{"steps":[{}]}`, `{"steps":[{"amount":null}]}`,
		`{"steps":[{"amount":2.5}]}`, `{"steps":[{"amount":3}]}`, `{"steps":[{"amount":-3}]}`,
		`{"steps":[{"amount":1e999}]}`, `{"steps":[{"amount":"1"}]}`,
		`{"steps":[{"amount":0,"button":"middle"}]}`,
		`{"steps":[{"amount":0,"extra":true}]}`,
		`{"steps":[{"amount":0},{"amount":1},{"amount":2}]}`,
		`{"steps":[{"amount":0}],"text":null}`,
		`{"steps":[{"amount":0}],"enabled":null}`,
		`{"steps":[{"amount":0}]} {}`,
	} {
		if err := ValidateArguments(json.RawMessage(raw), schema); err == nil {
			t.Errorf("invalid arguments accepted: %s", raw)
		}
	}
	for _, raw := range []string{
		`{"steps":[{"amount":-2,"button":"left"}],"text":"","enabled":false}`,
		`{"steps":[{"amount":0},{"amount":2,"button":"right"}],"text":"Zażółć 世界","enabled":true}`,
	} {
		if err := ValidateArguments(json.RawMessage(raw), schema); err != nil {
			t.Errorf("valid arguments rejected: %s: %v", raw, err)
		}
	}
}
