package apphost

import (
	"fmt"
	"math"
)

// Reject malformed/unbounded paths before pressing anything. Native bounds are
// checked against the current window immediately before gesture delivery.
func validateStroke(req Request) error {
	if req.Spacing < 0 || req.Spacing > 16 {
		return fmt.Errorf("stroke spacing must be between 1 and 16 native pixels (or 0 for default)")
	}
	if len(req.Points) < 2 || len(req.Points) > 256 {
		return fmt.Errorf("stroke requires 2 to 256 [x,y] points")
	}
	if req.Button != "" && req.Button != "left" && req.Button != "right" && req.Button != "middle" {
		return fmt.Errorf("stroke button must be left, right or middle")
	}
	length := 0.0
	for i, p := range req.Points {
		if len(p) != 2 || math.IsNaN(p[0]) || math.IsNaN(p[1]) || math.IsInf(p[0], 0) || math.IsInf(p[1], 0) || p[0] < 0 || p[1] < 0 || p[0] > 32767 || p[1] > 32767 {
			return fmt.Errorf("stroke points must be finite, nonnegative native [x,y] coordinates")
		}
		if i > 0 {
			length += math.Hypot(p[0]-req.Points[i-1][0], p[1]-req.Points[i-1][1])
		}
	}
	if length > 32768 {
		return fmt.Errorf("stroke path exceeds 32768 native pixels; split into smaller gestures")
	}
	return nil
}
