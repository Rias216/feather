//go:build windows

package apphost

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNativeCalculator(t *testing.T) {
	if os.Getenv("FEATHER_SMOKE") != "1" {
		t.Skip("set FEATHER_SMOKE=1")
	}
	m := NewManager()
	defer m.Close()
	m.Register("calculator-smoke", "tester")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := time.Now()
	res, err := m.Do(ctx, "calculator-smoke", Request{Action: "launch", Path: "calc.exe"})
	if err != nil {
		t.Fatal(err)
	}
	inst := res.(Instance)
	t.Logf("launch %s pid=%d hwnd=%d in %s", inst.Title, inst.PID, inst.HWND, time.Since(start))
	frameResult, err := m.Do(ctx, "calculator-smoke", Request{Action: "frame"})
	if err != nil {
		t.Fatal(err)
	}
	frame := frameResult.(*FrameResult)
	raw, err := base64.StdEncoding.DecodeString(strings.SplitN(frame.Data, ",", 2)[1])
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	min, max := uint32(65535), uint32(0)
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y += 3 {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x += 3 {
			r, g, b, _ := img.At(x, y).RGBA()
			v := (r + g + b) / 3
			if v < min {
				min = v
			}
			if v > max {
				max = v
			}
		}
	}
	if max-min < 2000 {
		t.Fatalf("preview has no rendered controls: intensity range %d..%d", min, max)
	}
	res, err = m.Do(ctx, "calculator-smoke", Request{Action: "inspect"})
	if err != nil {
		t.Fatal(err)
	}
	elems := res.(map[string]any)["elements"].([]UIElement)
	for _, e := range elems {
		t.Logf("%s %q id=%s patterns=%v value=%q", e.Type, e.Name, e.ID, e.Patterns, e.Value)
	}
	if len(elems) < 10 {
		t.Fatalf("missing calculator tree: %d controls", len(elems))
	}
	if _, err := m.Do(ctx, "calculator-smoke", Request{Action: "get", ElementID: "0"}); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("duplicate labels must require a ref: %v", err)
	}
	limited, err := m.Do(ctx, "calculator-smoke", Request{Action: "inspect", MaxElements: 3})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := limited.(map[string]any)
	if len(snapshot["elements"].([]UIElement)) > 3 || snapshot["truncated"] != true {
		t.Fatalf("inspection limit not honored: %+v", snapshot)
	}
	var seven UIElement
	for _, e := range elems {
		if e.Type == "Button" && (e.Name == "7" || strings.EqualFold(e.Name, "Seven") || e.ID == "num7Button") {
			seven = e
			break
		}
	}
	if seven.Ref == "" {
		t.Fatal("no native Seven control")
	}
	if _, err = m.Do(ctx, "calculator-smoke", Request{Action: "focus", Ref: seven.Ref}); err != nil {
		t.Fatal(err)
	}
	display, err := m.Do(ctx, "calculator-smoke", Request{Action: "get", ElementID: "150"})
	if err != nil || str(display.(map[string]any)["value"]) != "0" {
		t.Fatalf("focus invoked the button: %v, %v", display, err)
	}
	if _, err = m.Do(ctx, "calculator-smoke", Request{Action: "click", Ref: seven.Ref}); err != nil {
		t.Fatal(err)
	}
	res, err = m.Do(ctx, "calculator-smoke", Request{Action: "inspect"})
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, e := range res.(map[string]any)["elements"].([]UIElement) {
		if (e.Type == "Text" || e.Type == "Edit") && (strings.Contains(e.Value, "7") || strings.Contains(e.Name, "7")) {
			seen = true
		}
	}
	if !seen {
		t.Fatal("Seven invocation did not change display")
	}
	releaseUIA(inst.HWND)
	if _, err := m.Do(ctx, "calculator-smoke", Request{Action: "click", Ref: seven.Ref}); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("old worker ref reused: %v", err)
	}
}

// Opt-in read-only provider probe; never attaches, moves or closes the user's app.
func TestNativeExistingElectron(t *testing.T) {
	if os.Getenv("FEATHER_ELECTRON_SMOKE") != "1" {
		t.Skip("set FEATHER_ELECTRON_SMOKE=1 for read-only Discord probe")
	}
	hwnd, _, err := findWindow(0, "Discord")
	if err != nil {
		t.Skip(err)
	}
	defer releaseUIA(uintptr(hwnd))
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	start := time.Now()
	elems, err := uiaInspect(ctx, uintptr(hwnd), windowPID(hwnd), 100)
	if err != nil {
		t.Fatal(err)
	}
	virtual := 0
	for _, e := range elems {
		if e.Handle == 0 {
			virtual++
		}
	}
	t.Logf("Electron: %d controls, %d virtual controls in %s", len(elems), virtual, time.Since(start))
	if virtual == 0 {
		t.Fatal("Electron exposed no virtual controls")
	}
	for _, e := range elems {
		if e.Ref != "" {
			if _, err := uiaCall(ctx, "getvalue", map[string]any{"hwnd": uintptr(hwnd), "ref": e.Ref}); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
}
