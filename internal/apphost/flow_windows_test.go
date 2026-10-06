//go:build windows

package apphost

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestPrivateCheckedFlow(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("requires App Lab fixture")
	}
	m := NewManager()
	defer m.Close()
	m.Register("flow-test", "flow test")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	launch, err := m.Do(ctx, "flow-test", Request{Action: "launch", Path: fixture})
	if err != nil {
		t.Fatal(err)
	}
	app := launch.(Instance).ID
	roleCheck, err := m.Do(ctx, "flow-test", Request{Action: "flow", App: app, Steps: []Request{
		{Action: "expect", Target: "role:Text:App Lab C++ fixture", Text: "App Lab C++ fixture"},
		{Action: "expect", Target: "role:Button:Apply", Property: "name", Text: "Apply"},
	}})
	if err != nil || roleCheck.(map[string]any)["status"] != "complete" {
		t.Fatalf("role/name checks failed: %+v %v", roleCheck, err)
	}
	inputProof, err := m.Do(ctx, "flow-test", Request{Action: "flow", App: app, Steps: []Request{
		{Action: "click", Target: "role:Edit:App Lab C++ fixture", Via: "input"},
		{Action: "type", Text: "input route"},
		{Action: "expect", Target: "id:101", Text: "input route"},
	}})
	if err != nil || inputProof.(map[string]any)["status"] != "complete" {
		t.Fatalf("explicit input route failed: %+v %v", inputProof, err)
	}
	flow := Request{Action: "flow", App: app, Query: "Applied", Steps: []Request{{Action: "fill", Target: "id:101", Text: "flow proof"}, {Action: "invoke", Target: "Apply", Via: "input"}, {Action: "expect", Target: "id:104", Text: "Applied 1: flow proof"}}}
	result, err := m.Do(ctx, "flow-test", flow)
	if err != nil {
		t.Fatal(err)
	}
	if r := result.(map[string]any); r["status"] != "complete" || r["completed"] != 3 {
		t.Fatalf("flow failed: %+v", r)
	}
	proof, err := m.Do(ctx, "flow-test", Request{Action: "flow", App: app, Steps: []Request{{Action: "expect", Target: "id:104", Text: "Applied 1: flow proof"}}})
	if err != nil {
		t.Fatal(err)
	}
	if r := proof.(map[string]any); r["observation"] != nil || r["status"] != "complete" {
		t.Fatalf("successful proof did redundant observation: %+v", r)
	}
	// A false guard must stop before the following mutation.
	flow.Steps = []Request{{Action: "expect", Target: "id:104", Text: "wrong", TimeoutMs: 80}, {Action: "fill", Target: "id:101", Text: "must not run"}}
	result, err = m.Do(ctx, "flow-test", flow)
	if err != nil {
		t.Fatal(err)
	}
	if r := result.(map[string]any); r["status"] != "stopped" || r["completed"] != 0 || r["remaining"] != 1 {
		t.Fatalf("guard did not stop: %+v", r)
	}
	read, err := m.Do(ctx, "flow-test", Request{Action: "read", App: app, Target: "id:101"})
	if err != nil {
		t.Fatal(err)
	}
	if read.(map[string]any)["value"] != "flow proof" {
		t.Fatal("mutation after failed guard")
	}
	// Reject invalid packets before even the first valid mutation.
	flow.Steps = []Request{{Action: "fill", Target: "id:101", Text: "must not run"}, {Action: "exec", Text: "invalid"}}
	if _, err = m.Do(ctx, "flow-test", flow); err == nil {
		t.Fatal("invalid flow accepted")
	}
	read, err = m.Do(ctx, "flow-test", Request{Action: "read", App: app, Target: "id:101"})
	if err != nil || read.(map[string]any)["value"] != "flow proof" {
		t.Fatal("preflight had side effects", err)
	}
	t.Log("verified fill/invoke/expect without pixels; failed guard skipped mutation; invalid trailing action rejected before execution")
}
