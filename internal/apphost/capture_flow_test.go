package apphost

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

func TestMCPCaptureReturnsPixelsForTheReturnedAppWithoutExtraInput(t *testing.T) {
	var calls []Request
	server := appMCP(func(_ context.Context, req Request) (any, error) {
		calls = append(calls, req)
		if req.Action == "launch" {
			return map[string]any{"instance": map[string]any{"id": "new-owned-app"}, "observation": map[string]any{"text": "Button Ready"}}, nil
		}
		return &FrameResult{Data: "data:image/png;base64,YQ==", Width: 400, Height: 300, NativeWidth: 800, NativeHeight: 600}, nil
	})
	result, err := server.Call(t.Context(), "app", json.RawMessage(`{"action":"launch","path":"fixture.exe","capture":true,"landmarks":true}`))
	if err != nil || len(calls) != 2 || calls[1].Action != "frame" || calls[1].App != "new-owned-app" || !calls[1].Landmarks {
		t.Fatal(calls, err)
	}
	if result.StructuredContent["screenshot"] == nil || len(result.Content) != 3 || result.Content[2].Type != "image" {
		t.Fatal(result)
	}
}

func TestMCPCaptureFailureRetainsCompletedActionEvidence(t *testing.T) {
	inputs := 0
	server := appMCP(func(_ context.Context, req Request) (any, error) {
		if req.Action == "frame" {
			return nil, fmt.Errorf("provider cannot capture")
		}
		inputs++
		return map[string]any{"app": "a1", "status": "complete", "completed": 1}, nil
	})
	result, err := server.Call(t.Context(), "app", json.RawMessage(`{"action":"flow","app":"a1","observe":false,"capture":true,"steps":[{"action":"click","x":10,"y":20}]}`))
	if err != nil || inputs != 1 || result.StructuredContent["completed"] != float64(1) || result.StructuredContent["captureError"] == nil {
		t.Fatal(result, inputs, err)
	}
}
