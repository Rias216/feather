package apphost

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Validate the entire packet before the first side effect. A flow stays within
// one owner's app and cannot recursively execute more flows or shell commands.
func validateFlow(req Request) error {
	if len(req.Steps) == 0 || len(req.Steps) > 32 {
		return errors.New("flow requires 1 to 32 steps")
	}
	for i, step := range req.Steps {
		alias := step.Action
		step = normalizeRequest(step)
		if err := validateInputRoute(step); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
		if len(step.Steps) != 0 || step.App != "" && step.App != req.App {
			return fmt.Errorf("step %d: nested flows and app switching are not supported", i+1)
		}
		switch step.Action {
		case "get", "expect", "focus":
			if !hasTarget(step) {
				return fmt.Errorf("step %d: %s requires a target", i+1, step.Action)
			}
		case "type":
			if (alias == "fill" || alias == "set") && !hasTarget(step) {
				return fmt.Errorf("step %d: fill requires a target; explicit type without a target posts text at focus", i+1)
			}
		case "click":
			if !hasTarget(step) && !step.Coordinates && step.X == 0 && step.Y == 0 {
				return fmt.Errorf("step %d: click requires target or coordinates", i+1)
			}
		case "key":
			if step.Key == "" {
				return fmt.Errorf("step %d: key requires a key name", i+1)
			}
		case "scroll", "move":
		default:
			return fmt.Errorf("step %d: unsupported flow action %q", i+1, step.Action)
		}
		if step.TimeoutMs < 0 || step.TimeoutMs > 10000 {
			return fmt.Errorf("step %d: timeoutMs must be between 0 and 10000", i+1)
		}
		if err := validateExpectation(step); err != nil {
			return fmt.Errorf("step %d: %w", i+1, err)
		}
	}
	return nil
}

func validateInputRoute(req Request) error {
	if req.Via == "" {
		return nil
	}
	if req.Action != "click" || (req.Via != "native" && req.Via != "input") {
		return errors.New("via is supported for click/invoke only: native or input")
	}
	if !hasTarget(req) {
		return errors.New("via requires a control target; coordinate clicks already use window input")
	}
	return nil
}

func (m *Manager) doFlow(ctx context.Context, o *owner, req Request) (any, error) {
	inst, id := m.instanceFor(o, req.App)
	if inst == nil {
		return nil, errors.New("no active app instance; use list or launch PATH")
	}
	req.App = id
	if err := validateFlow(req); err != nil {
		return nil, err
	}
	inst.targetMu.RLock()
	window := uintptr(inst.targetHWND)
	inst.targetMu.RUnlock()
	if req.Window != 0 && req.Window != window {
		return nil, errors.New("app window changed; inspect before running flow")
	}
	if window == 0 {
		return nil, errors.New("app is changing windows; inspect before running flow")
	}
	for i, step := range req.Steps {
		if step.Window != 0 && step.Window != window {
			return nil, fmt.Errorf("step %d: window differs from flow window", i+1)
		}
	}
	started := time.Now()
	results := make([]map[string]any, 0, len(req.Steps))
	completed := 0
	status := "complete"
	for i, step := range req.Steps {
		step = normalizeRequest(step)
		step.App, step.Window = id, window
		start := time.Now()
		stepCtx := ctx
		cancel := func() {}
		if step.TimeoutMs > 0 && step.Action != "expect" {
			stepCtx, cancel = context.WithTimeout(ctx, time.Duration(step.TimeoutMs)*time.Millisecond)
		}
		value, err := m.Do(stepCtx, o.id, step)
		cancel()
		entry := map[string]any{"step": i + 1, "action": step.Action, "elapsedMs": float64(time.Since(start).Microseconds()) / 1000}
		if value != nil {
			entry["result"] = value
		}
		if err != nil {
			entry["error"] = err.Error()
			// Do not claim a failed provider call had no effect, and never retry it.
			entry["outcome"] = "failed"
			if step.Action != "get" && step.Action != "expect" {
				entry["outcome"] = "unknown; inspect before retrying"
			}
			results = append(results, entry)
			status = "stopped"
			break
		}
		entry["outcome"] = "returned"
		results = append(results, entry)
		completed++
	}
	result := map[string]any{"app": id, "status": status, "completed": completed, "remaining": len(req.Steps) - len(results), "steps": results}
	// Read fresh state even after a guard/provider failure. This is observation,
	// never a replay, and uses the current window if a handoff occurred.
	if status != "complete" || req.Observe || req.Query != "" || req.Path != "" {
		observe := m.Do
		if status == "complete" && req.Observe && req.Path == "" {
			observe = m.observeSettled
		}
		observation, err := observe(ctx, o.id, Request{Action: "snapshot", App: id, Query: req.Query, MaxElements: req.MaxElements, Interactive: req.Interactive, Overview: req.Overview, Path: req.Path})
		if err != nil {
			result["observationError"] = err.Error()
		} else {
			result["observation"] = observation
		}
	}
	result["elapsedMs"] = float64(time.Since(started).Microseconds()) / 1000
	return result, nil
}

func validateExpectation(req Request) error {
	if req.Property != "" && req.Property != "value" && req.Property != "name" && req.Property != "enabled" {
		return errors.New("expect property must be value, name or enabled")
	}
	if req.Action == "expect" && req.Property == "enabled" && req.Text != "true" && req.Text != "false" {
		return errors.New("expect enabled text must be true or false")
	}
	return nil
}

// Poll reads only; expected text is exact. The app can update asynchronously
// after an invoke or posted key without another agent/tool round trip.
func (m *Manager) expectValue(ctx context.Context, ownerID string, req Request) (any, error) {
	property := req.Property
	if property == "" {
		property = "value"
	}
	if err := validateExpectation(req); err != nil {
		return nil, err
	}
	if !hasTarget(req) {
		return nil, errors.New("expect requires a target")
	}
	if req.TimeoutMs < 0 || req.TimeoutMs > 10000 {
		return nil, errors.New("expect timeoutMs must be between 0 and 10000")
	}
	timeout := req.TimeoutMs
	if timeout == 0 {
		timeout = 1500
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	defer cancel()
	read := req
	read.Action = "get"
	var actual any
	for {
		value, err := m.Do(ctx, ownerID, read)
		if err != nil {
			var provider *nativeError
			if !errors.As(err, &provider) || !strings.Contains(provider.Message, "control not found:") {
				return map[string]any{"matched": false, "expected": req.Text, "actual": actual}, err
			}
		} else {
			payload, ok := value.(map[string]any)
			if !ok {
				return nil, errors.New("unexpected control read response")
			}
			actual = payload[property]
			matches := actual == req.Text
			if property == "enabled" {
				if enabled, ok := actual.(bool); ok {
					matches = fmt.Sprint(enabled) == req.Text
				}
			}
			if matches {
				return map[string]any{"matched": true, "value": actual}, nil
			}
		}
		timer := time.NewTimer(40 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return map[string]any{"matched": false, "expected": req.Text, "actual": actual}, fmt.Errorf("expected %q, got %q: %w", req.Text, actual, ctx.Err())
		case <-timer.C:
		}
	}
}
