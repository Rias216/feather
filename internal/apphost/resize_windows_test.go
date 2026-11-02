//go:build windows

package apphost

import "testing"

func TestIntegrationResizeAndCaptureBoundaries(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture}).(Instance)
	for _, size := range [][2]int{{64, 64}, {4096, 4096}, {560, 360}} {
		value := integrationAction(t, m, ctx, Request{Action: "resize", App: app.ID, Width: size[0], Height: size[1]}).(map[string]any)
		t.Logf("app requested %v, actual %v x %v", size, value["width"], value["height"])
		frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: app.ID, MaxWidth: 320}).(*FrameResult)
		if frame.NativeWidth != value["width"] || frame.NativeHeight != value["height"] || frame.Data == "" {
			t.Fatalf("valid resize produced an unusable capture: %+v vs %dx%d", value, frame.NativeWidth, frame.NativeHeight)
		}
	}
	for _, size := range [][2]int{{-1, 100}, {63, 100}, {100, 63}, {4097, 100}, {100, 4097}} {
		if _, err := m.Do(ctx, "audit", Request{Action: "resize", App: app.ID, Width: size[0], Height: size[1]}); err == nil {
			t.Errorf("invalid dimensions accepted: %v", size)
		}
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: ""})
	desktop := integrationAction(t, m, ctx, Request{Action: "desktop", Width: 640, Height: 480}).(Instance)
	for _, size := range [][2]int{{640, 480}, {4096, 4096}} {
		integrationAction(t, m, ctx, Request{Action: "resize", App: desktop.ID, Width: size[0], Height: size[1]})
		frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: desktop.ID, MaxWidth: 320}).(*FrameResult)
		if frame.NativeWidth != size[0] || frame.NativeHeight != size[1] || frame.Data == "" {
			t.Fatalf("desktop boundary %v captured as %dx%d", size, frame.NativeWidth, frame.NativeHeight)
		}
	}
}
