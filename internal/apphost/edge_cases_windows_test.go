//go:build windows

package apphost

import (
	"testing"
	"time"
)

func TestIntegrationWaitSelectors(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture, Ready: "id:apply"}).(map[string]any)
	if app["readyError"] != nil || app["observationError"] != nil {
		t.Fatalf("launch discovery failed: %+v", app)
	}
	id := app["instance"].(Instance).ID
	for _, selector := range []string{"id:apply", "role:Button:Apply", "role:Window:App Lab audit"} {
		start := time.Now()
		_, err := m.Do(ctx, "audit", Request{Action: "wait", App: id, Target: selector, TimeoutMs: 10000})
		t.Logf("wait %s: %s, error %v", selector, time.Since(start), err)
		if err != nil {
			t.Error(err)
		}
	}
}

func TestIntegrationDesktopResizeKeepsWindowsReachable(t *testing.T) {
	for _, state := range []string{"normal", "minimized", "taskbar", "maximized", "dialog"} {
		t.Run(state, func(t *testing.T) {
			m, fixture, ctx := integrationManager(t)
			desktop := integrationAction(t, m, ctx, Request{Action: "desktop", Width: 1920, Height: 1080}).(Instance)
			app := integrationAction(t, m, ctx, Request{Action: "launch", Desktop: desktop.ID, Path: fixture}).(Instance)
			windows := func() []DesktopWindow {
				return integrationAction(t, m, ctx, Request{Action: "windows", App: desktop.ID}).(map[string]any)["windows"].([]DesktopWindow)
			}
			awaitMinimized := func(minimized bool) {
				deadline := time.Now().Add(3 * time.Second)
				for time.Now().Before(deadline) {
					for _, window := range windows() {
						if window.Handle == app.HWND && window.Minimized == minimized {
							return
						}
					}
					time.Sleep(20 * time.Millisecond)
				}
				t.Fatalf("window did not reach minimized=%v", minimized)
			}
			integrationAction(t, m, ctx, Request{Action: "window", App: desktop.ID, Handle: app.HWND, Property: "move", X: 1200, Y: 700, Width: 580, Height: 400})
			switch state {
			case "minimized", "taskbar":
				integrationAction(t, m, ctx, Request{Action: "window", App: desktop.ID, Handle: app.HWND, Property: "minimize"})
				awaitMinimized(true)
			case "maximized":
				for _, phase := range []string{"down", "up"} {
					integrationAction(t, m, ctx, Request{Action: "pointer", App: desktop.ID, Phase: phase, X: 1320, Y: 716, Clicks: 2})
				}
			case "dialog":
				integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "id:modal"})
				integrationAction(t, m, ctx, Request{Action: "wait", App: app.ID, Target: "role:Button:OK", TimeoutMs: 5000})
			}
			integrationAction(t, m, ctx, Request{Action: "resize", App: desktop.ID, Width: 640, Height: 480})
			if state == "minimized" || state == "taskbar" {
				awaitMinimized(true) // resizing must not restore the app as a side effect
				if state == "taskbar" {
					integrationAction(t, m, ctx, Request{Action: "expect", App: desktop.ID, Target: "role:Button:App Lab audit", Property: "enabled", Text: "true", TimeoutMs: 5000})
					integrationAction(t, m, ctx, Request{Action: "invoke", App: desktop.ID, Target: "role:Button:App Lab audit"})
				} else {
					integrationAction(t, m, ctx, Request{Action: "window", App: desktop.ID, Handle: app.HWND, Property: "restore"})
				}
				awaitMinimized(false)
			}
			// Restoring is asynchronous. Wait for the shell to apply bounds
			// after the application has restored its own cached position.
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				unreachable := false
				for _, window := range windows() {
					unreachable = unreachable || !window.Minimized && (window.X < 0 || window.X+100 > 640 || window.Y < 0 || window.Y+32 > 480-desktopTaskbarHeight)
				}
				if !unreachable {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			found := false
			for _, window := range windows() {
				found = found || window.Handle == app.HWND
				if !window.Minimized && (window.X < 0 || window.X+100 > 640 || window.Y < 0 || window.Y+32 > 480-desktopTaskbarHeight) {
					t.Fatalf("shrinking the desktop left an owned window unreachable: %+v", window)
				}
			}
			if !found {
				t.Fatal("resizing lost the app window")
			}
			if state == "dialog" {
				integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "role:Button:OK"})
			}
		})
	}
}

func TestIntegrationFlowStopsWithoutRepeatingWrites(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture}).(Instance)
	result := integrationAction(t, m, ctx, Request{Action: "flow", App: app.ID, Steps: []Request{
		{Action: "fill", Target: "id:editor", Text: "written once"},
		{Action: "expect", Target: "id:editor", Text: "does not match", TimeoutMs: 100},
		{Action: "fill", Target: "id:editor", Text: "must not run"},
	}}).(map[string]any)
	if result["status"] != "stopped" || result["completed"] != 1 || result["remaining"] != 1 || result["observation"] == nil {
		t.Fatalf("incorrect partial-flow evidence: %+v", result)
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: "written once"})
}
