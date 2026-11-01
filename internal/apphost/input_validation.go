package apphost

import (
	"fmt"
	"math"
	"strings"
)

// Check deterministic input errors before a flow starts, and before any direct
// action acquires/focuses a control. Window-dependent bounds are checked again
// immediately before native delivery.
func validateInput(req Request) error {
	switch req.Action {
	case "type":
		if strings.ContainsRune(req.Text, 0) {
			return fmt.Errorf("app text cannot contain NUL characters")
		}
	case "key":
		if _, key := parseKeyCombo(req.Key); key == 0 {
			return fmt.Errorf("unsupported key %q", req.Key)
		}
	case "click", "pointer":
		if req.Button != "" && !strings.EqualFold(req.Button, "left") && !strings.EqualFold(req.Button, "right") && !strings.EqualFold(req.Button, "middle") {
			return fmt.Errorf("pointer button must be left, right or middle")
		}
		if req.Clicks < 0 || req.Clicks > 2 {
			return fmt.Errorf("clicks must be 1 or 2 (or 0 for default)")
		}
	case "scroll":
		if req.Delta < -100 || req.Delta > 100 || req.WheelDelta < -12000 || req.WheelDelta > 12000 {
			return fmt.Errorf("scroll delta must be between -100 and 100; wheelDelta between -12000 and 12000")
		}
	}
	if req.Action == "move" || req.Action == "window" && req.Property == "move" || req.Action == "pointer" && req.Phase != "cancel" || (req.Action == "click" || req.Action == "scroll") && !hasTarget(req) {
		if math.IsNaN(req.X) || math.IsNaN(req.Y) || math.IsInf(req.X, 0) || math.IsInf(req.Y, 0) || req.X < 0 || req.Y < 0 || req.X > 32767 || req.Y > 32767 {
			return fmt.Errorf("mouse coordinates must be finite native pixels between 0 and 32767")
		}
	}
	return nil
}
