//go:build windows

package apphost

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestPrivateViewportGestures(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("set FEATHER_LAB_FIXTURE")
	}
	for _, mode := range []string{"isolated", "compatibility"} {
		t.Run(mode, func(t *testing.T) {
			m := NewManager()
			defer m.Close()
			m.Register("gestures", "tester")
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			do := func(req Request) any {
				t.Helper()
				value, err := m.Do(ctx, "gestures", req)
				if err != nil {
					t.Fatal(req, err)
				}
				return value
			}
			app := do(Request{Action: "launch", Path: fixture, Mode: mode}).(Instance)
			inspect := do(Request{Action: "inspect", App: app.ID}).(map[string]any)["elements"].([]UIElement)
			var status UIElement
			for _, e := range inspect {
				if e.ID == "104" {
					status = e
				}
			}
			check := func(expected string) {
				t.Helper()
				until := time.Now().Add(time.Second)
				for time.Now().Before(until) {
					value := do(Request{Action: "get", App: app.ID, Ref: status.Ref}).(map[string]any)
					if value["name"] == expected {
						return
					}
					time.Sleep(10 * time.Millisecond)
				}
				t.Fatal("expected", expected)
			}
			var before, after point
			cursor := modUser32.NewProc("GetCursorPos")
			cursor.Call(uintptr(unsafe.Pointer(&before)))
			do(Request{Action: "pointer", App: app.ID, Phase: "down", X: 350, Y: 125})
			check("Pointer pressed")
			// Cross into another child. The pressed canvas must receive the move
			// and release in its own coordinate space.
			do(Request{Action: "pointer", App: app.ID, Phase: "move", X: 30, Y: 75})
			check("Pointer dragged")
			do(Request{Action: "pointer", App: app.ID, Phase: "up", X: 30, Y: 75})
			check("Pointer released")
			do(Request{Action: "pointer", App: app.ID, Phase: "down", X: 350, Y: 125})
			do(Request{Action: "pointer", App: app.ID, Phase: "cancel"})
			check("Pointer released")
			if _, err := m.Do(ctx, "gestures", Request{Action: "pointer", App: app.ID, Phase: "move", X: 350, Y: 125}); err == nil {
				t.Fatal("orphan drag accepted")
			}
			do(Request{Action: "scroll", App: app.ID, X: 350, Y: 125, WheelDelta: -5})
			check("Wheel -5")
			do(Request{Action: "scroll", App: app.ID, X: 350, Y: 125, WheelDelta: -115})
			check("Wheel -120")
			do(Request{Action: "scroll", App: app.ID, X: 350, Y: 125, WheelDelta: 20, Key: "horizontal"})
			check("Horizontal 20")
			// Standard buttons should fire once with the same pointer path.
			do(Request{Action: "pointer", App: app.ID, Phase: "down", X: 50, Y: 125})
			do(Request{Action: "pointer", App: app.ID, Phase: "up", X: 50, Y: 125})
			check("Applied 1: ")
			cursor.Call(uintptr(unsafe.Pointer(&after)))
			if before != after {
				t.Fatal("gesture moved global pointer")
			}
			frame := do(Request{Action: "frame", App: app.ID, Quality: 82, MaxWidth: 400}).(*FrameResult)
			if frame.CaptureMs <= 0 || !strings.HasPrefix(frame.Data, "data:image/jpeg;base64,") {
				t.Fatal("missing frame timing or pixels", frame.CaptureMs)
			}
			// Exercise bitmap reallocation and revision changes across quality/size.
			larger := do(Request{Action: "frame", App: app.ID, Quality: 90, Revision: frame.Revision}).(*FrameResult)
			if larger.Unchanged || larger.Width <= frame.Width || larger.Revision == frame.Revision {
				t.Fatal("resolution revision was reused")
			}
			raw, _ := base64.StdEncoding.DecodeString(strings.SplitN(larger.Data, ",", 2)[1])
			pixels, _, err := image.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			// This client-edge pixel is white in the fixture. Capturing an outer
			// window without cropping puts the black left border here instead.
			r, g, b, _ := pixels.At(0, 50).RGBA()
			if r < 0xe000 || g < 0xe000 || b < 0xe000 {
				t.Fatal("preview contains nonclient border", r, g, b)
			}
			do(Request{Action: "resize", App: app.ID, Width: 800, Height: 600})
			resized := do(Request{Action: "frame", App: app.ID, Quality: 82}).(*FrameResult)
			if resized.NativeWidth != 800 || resized.NativeHeight != 600 {
				t.Fatal("client resize", resized.NativeWidth, resized.NativeHeight)
			}
			if _, err := m.Do(ctx, "gestures", Request{Action: "resize", App: app.ID, Width: 10000, Height: 600}); err == nil {
				t.Fatal("unbounded resize accepted")
			}
		})
	}
}
