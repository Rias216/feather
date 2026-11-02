package apphost

import (
	"math"
	"strings"
	"testing"
)

func TestFlowRejectsInvalidInputBeforeAnyStep(t *testing.T) {
	invalid := []Request{
		{Action: "fill", Text: "missing target"},
		{Action: "type", Target: "id:", Text: "must not reach focus"},
		{Action: "key", Target: "role::editor", Key: "Ctrl+A"},
		{Action: "fill", Target: "id:editor", Text: "nul\x00text"},
		{Action: "press", Key: "Ctrll+A"},
		{Action: "invoke", Target: "id:apply", Button: "right"},
		{Action: "invoke", Target: "id:apply", Clicks: 2, Via: "native"},
		{Action: "click", Coordinates: true, X: math.NaN()},
		{Action: "move", Y: math.Inf(1)},
		{Action: "scroll", Delta: 101},
		{Action: "scroll", WheelDelta: -12001},
		{Action: "stroke", Points: [][]float64{{0, 0}, nil}},
		{Action: "expect", Target: "id:apply", Property: "enabled", Text: "yes"},
		{Action: "expect", Target: "id:apply", TimeoutMs: 10001},
		{Action: "fill", Target: "id:editor", AppFile: "../host.txt"},
		{Action: "fill", Target: "id:editor", Commit: "Ctrl+S"},
		{Action: "invoke", Target: "id:apply", App: "other"},
		{Action: "flow", Steps: []Request{{Action: "read", Target: "id:editor"}}},
		{Action: "exec", Text: "should never execute"},
	}
	for _, step := range invalid {
		t.Run(step.Action+"/"+step.Property+"/"+step.Button+"/"+step.Key+"/"+step.Text, func(t *testing.T) {
			err := validateFlow(Request{App: "a1", Steps: []Request{{Action: "fill", Target: "id:editor", Text: "first mutation"}, step}})
			if err == nil || !strings.Contains(err.Error(), "step 2:") {
				t.Fatalf("invalid second step was not rejected during preflight: %+v: %v", step, err)
			}
		})
	}
}

func TestFlowAndNativeInputBoundaries(t *testing.T) {
	for _, count := range []int{0, 1, 32, 33} {
		steps := make([]Request, count)
		for i := range steps {
			steps[i] = Request{Action: "fill", Target: "id:editor", Text: ""}
		}
		if err := validateFlow(Request{Steps: steps}); (err == nil) != (count >= 1 && count <= 32) {
			t.Errorf("%d steps: %v", count, err)
		}
	}
	for _, req := range []Request{
		{Action: "type", ElementID: "editor", Text: ""},
		{Action: "type", ElementID: "editor", Text: "Zażółć — 世界\r\n"},
		{Action: "click", ElementID: "apply", Button: "left"},
		{Action: "click", ElementID: "apply", Button: "right", Via: "input", Clicks: 2},
		{Action: "click", Coordinates: true, X: 0, Y: 0, Button: "right"},
		{Action: "move", X: 32767, Y: 32767},
		{Action: "scroll", Delta: -100, WheelDelta: 12000},
	} {
		if err := validateInput(req); err != nil {
			t.Errorf("valid boundary rejected: %+v: %v", req, err)
		}
	}
}

func TestMalformedSelectorsNeverBecomeUntargetedInput(t *testing.T) {
	for _, selector := range []string{"id:", "hwnd:0", "hwnd:oops", "role:Edit:", "role::editor", "role:Edit"} {
		for _, action := range []string{"type", "key", "focus", "click", "wait"} {
			req := normalizeRequest(Request{Action: action, Target: selector, Text: "must not type", Key: "Ctrl+A"})
			if err := validateInput(req); err == nil {
				t.Errorf("%s accepted malformed selector %q", action, selector)
			}
			cliReq := Request{Action: action, Text: "must not type", Key: "Ctrl+A"}
			parseTarget(&cliReq, selector)
			if err := validateInput(cliReq); err == nil {
				t.Errorf("CLI %s accepted malformed selector %q", action, selector)
			}
		}
	}
}

func TestKeyCombosNeverMapPunctuationToUnrelatedVirtualKeys(t *testing.T) {
	for _, key := range []string{"", "Ctrl+", "Ctrll+A", "Ctrl++", ";", "[", "Ctrl+[", "é", "F13"} {
		if _, code := parseKeyCombo(key); code != 0 {
			t.Errorf("unsupported chord %q mapped to virtual key %x", key, code)
		}
	}
	for _, key := range []string{"Ctrl+A", "Shift+Tab", "Alt+F4", "Ctrl+Shift+S", "Enter", "Escape", "PageDown", "F12", "0", "z"} {
		if _, code := parseKeyCombo(key); code == 0 {
			t.Errorf("supported chord %q rejected", key)
		}
	}
}

func TestStrokeBoundaries(t *testing.T) {
	for _, count := range []int{0, 1, 2, 256, 257} {
		points := make([][]float64, count)
		for i := range points {
			points[i] = []float64{float64(i), float64(i)}
		}
		if err := validateStroke(Request{Points: points}); (err == nil) != (count >= 2 && count <= 256) {
			t.Errorf("%d points: %v", count, err)
		}
	}
	for _, points := range [][][]float64{
		{{0, 0}, {math.NaN(), 1}}, {{0, 0}, {-1, 1}}, {{0, 0}, {32768, 1}},
		{{0, 0}, {32767, 32767}}, {{0, 0}, {1}},
	} {
		if err := validateStroke(Request{Points: points}); err == nil {
			t.Errorf("invalid stroke accepted: %v", points)
		}
	}
}

func FuzzRequestValidation(f *testing.F) {
	for _, input := range []string{"", "fill", "role:Button:Apply", "ref:worker:1", "hwnd:0", "id:123", "Ctrl+A", "\x00"} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, input string) {
		req := normalizeRequest(Request{Action: "fill", Target: input, Text: input})
		_ = validateInput(req)
		_ = validateFlow(Request{App: "a1", Steps: []Request{req}})
		_ = validAppFile(input)
		_, _ = parseKeyCombo(input)
	})
}
