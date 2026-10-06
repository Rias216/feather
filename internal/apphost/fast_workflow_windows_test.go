//go:build windows

package apphost

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrivateReadinessFlowAndNestedScreenshot(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("requires App Lab fixture")
	}
	m := NewManager()
	defer m.Close()
	m.Register("readiness-test", "readiness test")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	launch, err := m.Do(ctx, "readiness-test", Request{Action: "launch", Path: fixture, Args: []string{"--delayed-enable"}})
	if err != nil {
		t.Fatal(err)
	}
	app := launch.(Instance).ID
	flow := Request{Action: "flow", App: app, Observe: true, Overview: true, Steps: []Request{
		{Action: "expect", Target: "Apply", Property: "enabled", Text: "false"},
		{Action: "fill", Target: "id:101", Text: "ready proof"},
		{Action: "expect", Target: "Apply", Property: "enabled", Text: "true"},
		{Action: "invoke", Target: "Apply"},
		{Action: "expect", Target: "id:104", Text: "Applied 1: ready proof"},
	}}
	result, err := m.Do(ctx, "readiness-test", flow)
	if err != nil {
		t.Fatal(err)
	}
	r := result.(map[string]any)
	if r["status"] != "complete" || r["completed"] != 5 {
		t.Fatalf("readiness flow failed: %+v", r)
	}
	t.Logf("delayed readiness + fill/invoke/proof: %v ms", r["elapsedMs"])
	// A readiness timeout must skip its following mutation.
	flow.Steps = []Request{{Action: "expect", Target: "Apply", Property: "enabled", Text: "false", TimeoutMs: 80}, {Action: "fill", Target: "id:101", Text: "must not run"}}
	result, err = m.Do(ctx, "readiness-test", flow)
	if err != nil || result.(map[string]any)["status"] != "stopped" {
		t.Fatalf("readiness guard did not stop: %+v %v", result, err)
	}
	read, err := m.Do(ctx, "readiness-test", Request{Action: "read", App: app, Target: "id:101"})
	if err != nil || read.(map[string]any)["value"] != "ready proof" {
		t.Fatalf("mutation after failed readiness check: %+v %v", read, err)
	}
	path := filepath.Join(t.TempDir(), "missing", "nested", "proof.png")
	if _, err := m.Do(ctx, "readiness-test", Request{Action: "screenshot", App: app, Path: path}); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := png.Decode(f); err != nil {
		t.Fatalf("nested screenshot is not a PNG: %v", err)
	}
}

// Disposable profile: exercise real Electron controls without touching the
// user's GitHub Desktop session, repositories, account or remotes.
func TestPrivateGitHubDesktopFastFlow(t *testing.T) {
	executable := os.Getenv("FEATHER_GITHUB_DESKTOP")
	if executable == "" {
		t.Skip("set FEATHER_GITHUB_DESKTOP to an installed versioned executable")
	}
	m := NewManager()
	defer m.Close()
	m.Register("github-fast-test", "GitHub fast test")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	launch, err := m.Do(ctx, "github-fast-test", Request{Action: "launch", Path: executable, Args: []string{"--user-data-dir=" + t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	app := launch.(Instance).ID
	if _, err := m.Do(ctx, "github-fast-test", Request{Action: "wait", App: app, ElementID: "Skip this step", TimeoutMs: 10000}); err != nil {
		t.Fatal(err)
	}
	result, err := m.Do(ctx, "github-fast-test", Request{Action: "flow", App: app, Observe: true, Overview: true, Steps: []Request{
		{Action: "expect", Target: "role:Button:Skip this step", Property: "enabled", Text: "true"},
		{Action: "invoke", Target: "role:Button:Skip this step", Via: "input"},
		{Action: "expect", Target: "role:Text:Configure Git", Text: "Configure Git", TimeoutMs: 5000},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r := result.(map[string]any)
	if r["status"] != "complete" || r["completed"] != 3 {
		t.Fatalf("Electron guarded input failed: %+v", r)
	}
	observation := r["observation"].(map[string]any)
	if strings.Contains(observation["text"].(string), "[0]") || observation["matched"].(int) >= observation["scanned"].(int) {
		t.Fatalf("overview did not filter Electron tree: %+v", observation)
	}
	t.Logf("GitHub Desktop readiness/invoke/postcondition + overview: %v ms; %v/%v controls", r["elapsedMs"], observation["matched"], observation["scanned"])
	result, err = m.Do(ctx, "github-fast-test", Request{Action: "flow", App: app, Steps: []Request{
		{Action: "invoke", Target: "role:Button:Cancel", Via: "input"},
		{Action: "expect", Target: "role:Button:Skip this step", Property: "enabled", Text: "true", TimeoutMs: 5000},
	}})
	if err != nil || result.(map[string]any)["status"] != "complete" {
		t.Fatalf("return to welcome failed: %+v %v", result, err)
	}
}
