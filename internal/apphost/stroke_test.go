package apphost

import (
	"context"
	"encoding/json"
	"math"
	"testing"
)

func TestStrokeRejectsInvalidPacketBeforeAnyInput(t *testing.T) {
	for _, points := range [][][]float64{nil, {{1, 2}}, {{1}, {2, 3}}, {{1, 2, 3}, {2, 3}}, {{-1, 2}, {2, 3}}, {{math.NaN(), 2}, {2, 3}}, {{1, 2}, {math.Inf(1), 3}}, {{0, 0}, {32767, 32767}}} {
		if validateFlow(Request{Steps: []Request{{Action: "fill", Target: "id:101", Text: "must not write"}, {Action: "stroke", Points: points}}}) == nil {
			t.Fatalf("accepted invalid stroke %v", points)
		}
	}
	calls := 0
	server := appMCP(func(_ context.Context, _ Request) (any, error) { calls++; return nil, nil })
	_, err := server.Call(t.Context(), "app", json.RawMessage(`{"action":"flow","steps":[{"action":"fill","target":"id:101","text":"must not write"},{"action":"stroke","points":[[1],[2,3]]}]}`))
	if err == nil || calls != 0 {
		t.Fatal("malformed stroke reached application", calls, err)
	}
}

func TestStrokeMCPRetainsPathAndCanBatchToolChoice(t *testing.T) {
	req, err := appToolRequest("app_flow", json.RawMessage(`{"app":"a1","observe":false,"geometry":true,"steps":[{"action":"press","key":"p"},{"action":"stroke","points":[[10,20],[30,40],[50,20]],"button":"right","stamp":true,"spacing":4}]}`))
	if err != nil || req.Observe || !req.Geometry || len(req.Steps) != 2 || len(req.Steps[1].Points) != 3 || req.Steps[1].Button != "right" || !req.Steps[1].Stamp || req.Steps[1].Spacing != 4 {
		t.Fatal(req, err)
	}
}

func TestMCPSingleInvokeKeepsRouteOnStepOnly(t *testing.T) {
	for _, via := range []string{"native", "input"} {
		req, err := appToolRequest("app_action", json.RawMessage(`{"action":"invoke","app":"a1","target":"role:MenuItem:File","via":"`+via+`"}`))
		if err != nil || req.Via != "" || len(req.Steps) != 1 || req.Steps[0].Via != via || validateInputRoute(req) != nil {
			t.Fatal(req, err)
		}
	}
}
