//go:build windows

package apphost

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"os"
	"path/filepath"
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
	observer := observeSystemPointer(t)
	for _, mode := range []string{"isolated"} {
		t.Run(mode, func(t *testing.T) {
			m := NewManager()
			defer m.Close()
			m.Register("gestures", "tester")
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			do := func(req Request) any {
				t.Helper()
				var before, after point
				cursor := modUser32.NewProc("GetPhysicalCursorPos")
				type inputInfo struct{ Size, Tick uint32 }
				beforeInput, afterInput := inputInfo{Size: 8}, inputInfo{Size: 8}
				input := modUser32.NewProc("GetLastInputInfo")
				pointerAction := req.Action == "pointer" || req.Action == "stroke" || req.Action == "scroll" || req.Action == "move" || req.Action == "click"
				if pointerAction {
					observer.flush(t)
				}
				physical, injected := observer.physical.Load(), observer.injected.Load()
				if pointerAction {
					cursor.Call(uintptr(unsafe.Pointer(&before)))
					input.Call(uintptr(unsafe.Pointer(&beforeInput)))
				}
				value, err := m.Do(ctx, "gestures", req)
				if pointerAction {
					cursor.Call(uintptr(unsafe.Pointer(&after)))
					observer.flush(t)
					if before != after {
						observer.awaitInput(t, physical, injected)
					}
					input.Call(uintptr(unsafe.Pointer(&afterInput)))
					if observer.injected.Load() != injected {
						t.Fatal("global mouse input was injected during an app action")
					}
					if before != after && beforeInput.Tick == afterInput.Tick && observer.physical.Load() == physical {
						t.Fatalf("%s moved global pointer: before=%+v after=%+v", req.Action, before, after)
					}
					if before != after {
						t.Log("physical/input-desktop activity overlapped the action; pointer invariant checked by the global-input API guard and other quiet actions")
					}
				}
				if err != nil {
					t.Fatal(req, err)
				}
				return value
			}
			app := do(Request{Action: "launch", Path: fixture, Mode: mode}).(Instance)
			inspect := do(Request{Action: "inspect", App: app.ID}).(map[string]any)["elements"].([]UIElement)
			geometry := do(Request{Action: "snapshot", App: app.ID, Query: "Gesture canvas", Compact: true, Geometry: true}).(map[string]any)
			if !strings.Contains(geometry["text"].(string), "bounds=330,112,120,40") {
				t.Fatal("missing native surface geometry", geometry)
			}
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
			// A complete path crosses child controls but keeps its original target,
			// preserves release and publishes native cursor coordinates.
			do(Request{Action: "stroke", App: app.ID, Points: [][]float64{{350, 125}, {355, 130}, {30, 75}}})
			check("Pointer released")
			if _, err := m.Do(ctx, "gestures", Request{Action: "stroke", App: app.ID, Points: [][]float64{{350, 125}, {10000, 10000}}}); err == nil {
				t.Fatal("stroke accepted an out-of-window endpoint")
			}
			do(Request{Action: "stroke", App: app.ID, Points: [][]float64{{350, 125}, {360, 125}}})
			check("Pointer released")
			cursorFrame := do(Request{Action: "frame", App: app.ID, Quality: 82, Landmarks: true}).(*FrameResult)
			if len(cursorFrame.Regions) == 0 || cursorFrame.Surface != app.HWND {
				t.Fatal("capture omitted observed regions/surface", cursorFrame.Regions, cursorFrame.Surface)
			}
			if cursorFrame.Cursor == nil || cursorFrame.Cursor.X != 360 || cursorFrame.Cursor.Y != 125 || cursorFrame.Cursor.Action != "stroke" {
				t.Fatal("screenshot omitted app-local stroke position", cursorFrame.Cursor)
			}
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
			frame := do(Request{Action: "frame", App: app.ID, Quality: 82, MaxWidth: 400}).(*FrameResult)
			if len(frame.Regions) != 0 {
				t.Fatal("opt-in analysis leaked into ordinary preview", frame.Regions)
			}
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
			do(Request{Action: "fill", App: app.ID, Target: "id:101", AppFile: "chosen output.txt", Commit: "Enter"})
			expectedPath := filepath.Join(app.DataDir, "chosen output.txt")
			value := do(Request{Action: "read", App: app.ID, Target: "id:101"}).(map[string]any)["value"]
			if value != expectedPath {
				t.Fatal("private path binding did not reach observed field", value, expectedPath)
			}
		})
	}
}
