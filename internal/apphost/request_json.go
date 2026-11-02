package apphost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// encoding/json accepts null for scalar Go fields without changing their
// values. Input requests cannot treat null text as an intentional clear, or
// null window/coordinate fields as the default input route.
func (r *Request) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if fields == nil {
		return fmt.Errorf("app request must be a JSON object")
	}
	targetSpecified := false
	for name, raw := range fields {
		targetSpecified = targetSpecified || strings.EqualFold(name, "target")
		collection := false
		switch strings.ToLower(name) {
		case "args", "colors", "points", "steps":
			collection = true
		case "docked": // legacy optional boolean pointer
			continue
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			if collection { // an absent collection still has normal validation
				continue
			}
			return fmt.Errorf("request field %q cannot be null", name)
		}
		if collection && nullArrayItem(raw) {
			return fmt.Errorf("request field %q cannot contain null items", name)
		}
		if strings.EqualFold(name, "steps") {
			// Flows cannot nest. Check this before typed decoding would call
			// UnmarshalJSON recursively on an unbounded chain of child flows.
			var steps []struct{ Steps []json.RawMessage }
			if json.Unmarshal(raw, &steps) == nil {
				for _, step := range steps {
					if len(step.Steps) != 0 {
						return fmt.Errorf("nested flows are not supported")
					}
				}
			}
		}
	}
	// Keep normal json.Unmarshal merge semantics for CLI defaults such as --app.
	type wireRequest Request
	decoded := wireRequest(*r)
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	decoded.targetSpecified = decoded.targetSpecified || targetSpecified
	*r = Request(decoded)
	return nil
}

func nullArrayItem(raw json.RawMessage) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false // the typed decoder reports malformed input
	}
	pending := []any{value}
	for len(pending) > 0 {
		last := len(pending) - 1
		item := pending[last]
		pending = pending[:last]
		if item == nil {
			return true
		}
		if items, ok := item.([]any); ok {
			pending = append(pending, items...)
		}
		// Objects are decoded as child Requests, which validate their own
		// fields. Iterating arrays here keeps extreme nesting linear in size.
	}
	return false
}
