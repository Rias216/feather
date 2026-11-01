package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
)

// ValidateArguments enforces the types and bounds used by Feather's tool
// schemas before decoding into Go structs, where JSON null would otherwise
// silently become a zero value. Nested arrays and objects are checked too, so
// an invalid trailing flow step cannot follow an already-executed mutation.
func ValidateArguments(raw json.RawMessage, schema map[string]any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("invalid trailing tool arguments")
	}
	return validateArgument(value, schema, "arguments")
}

func validateArgument(value any, schema map[string]any, path string) error {
	kind, _ := schema["type"].(string)
	invalidType := func() error { return fmt.Errorf("%s must be %s", path, kind) }
	switch kind {
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			return invalidType()
		}
		properties, _ := schema["properties"].(map[string]any)
		required, _ := schema["required"].([]string)
		for _, key := range required {
			if _, ok := object[key]; !ok {
				return fmt.Errorf("%s requires %s", path, key)
			}
		}
		for key, item := range object {
			property, ok := properties[key].(map[string]any)
			if !ok {
				if schema["additionalProperties"] == false {
					return fmt.Errorf("%s does not accept %q", path, key)
				}
				continue
			}
			if err := validateArgument(item, property, path+"."+key); err != nil {
				return err
			}
		}
	case "array":
		items, ok := value.([]any)
		if !ok {
			return invalidType()
		}
		if low, ok := schema["minItems"].(int); ok && len(items) < low {
			return fmt.Errorf("%s requires at least %d items", path, low)
		}
		if high, ok := schema["maxItems"].(int); ok && len(items) > high {
			return fmt.Errorf("%s allows at most %d items", path, high)
		}
		itemSchema, _ := schema["items"].(map[string]any)
		for i, item := range items {
			if err := validateArgument(item, itemSchema, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "string":
		text, ok := value.(string)
		if !ok {
			return invalidType()
		}
		if allowed, ok := schema["enum"].([]string); ok && !slices.Contains(allowed, text) {
			return fmt.Errorf("%s must be one of %q", path, allowed)
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return invalidType()
		}
	case "number", "integer":
		number, ok := value.(json.Number)
		if !ok {
			return invalidType()
		}
		n, err := number.Float64()
		if err != nil || math.IsInf(n, 0) || kind == "integer" && math.Trunc(n) != n {
			return invalidType()
		}
		if low, ok := schema["minimum"].(int); ok && n < float64(low) {
			return fmt.Errorf("%s must be at least %d", path, low)
		}
		if high, ok := schema["maximum"].(int); ok && n > float64(high) {
			return fmt.Errorf("%s must be at most %d", path, high)
		}
	}
	return nil
}
