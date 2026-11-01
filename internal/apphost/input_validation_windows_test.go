//go:build windows

package apphost

import (
	"os"
	"testing"
)

func TestPrivateInvalidInputDoesNotMutateEarlierFlowFields(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("requires App Lab fixture")
	}
	m := NewManager()
	defer m.Close()
	m.Register("invalid-input", "Invalid input regression")
	value, err := m.Do(t.Context(), "invalid-input", Request{Action: "launch", Path: fixture})
	if err != nil {
		t.Fatal(err)
	}
	app := value.(Instance)
	if _, err := m.Do(t.Context(), "invalid-input", Request{Action: "fill", App: app.ID, Target: "id:101", Text: "original"}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []Request{
		{Action: "type", Text: "bad\x00text"},
		{Action: "click", Coordinates: true, Button: "typo"},
		{Action: "scroll", Delta: 1000000000},
		{Action: "press", Key: "Typo+Delete"},
	} {
		_, err := m.Do(t.Context(), "invalid-input", Request{Action: "flow", App: app.ID, Steps: []Request{
			{Action: "fill", Target: "id:101", Text: "must not write"}, step,
		}})
		if err == nil {
			t.Fatalf("invalid flow was not rejected before execution: %+v", step)
		}
		value, err := m.Do(t.Context(), "invalid-input", Request{Action: "read", App: app.ID, Target: "id:101"})
		if err != nil || value.(map[string]any)["value"] != "original" {
			t.Fatalf("invalid flow changed the field: %+v, %v", value, err)
		}
	}
	// Exercise the low-level typing path too: a NUL must be an error, never a
	// panic in syscall.StringToUTF16 or partial delivery of the prefix.
	if err := typeDirect(nativeHandle(app.HWND), "bad\x00text"); err == nil {
		t.Fatal("direct typing accepted a NUL")
	}
}

func TestKeyComboNeverDropsUnknownModifiers(t *testing.T) {
	for _, combo := range []string{"Typo+Delete", "Meta+Backspace", "Ctrl++S", "+Enter", "Ctrl+Typo+S"} {
		if _, key := parseKeyCombo(combo); key != 0 {
			t.Errorf("malformed chord %q became virtual key %d", combo, key)
		}
	}
}

func TestPrivatePreviewSupportsClientSizeBoundaries(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("requires App Lab fixture")
	}
	m := NewManager()
	defer m.Close()
	m.Register("resize-boundary", "Resize boundary regression")
	value, err := m.Do(t.Context(), "resize-boundary", Request{Action: "launch", Path: fixture, Args: []string{"--size-boundaries"}})
	if err != nil {
		t.Fatal(err)
	}
	app := value.(Instance)
	for _, size := range [][2]int{{64, 64}, {4096, 64}, {64, 4096}, {4096, 4096}} {
		if _, err := m.Do(t.Context(), "resize-boundary", Request{Action: "resize", App: app.ID, Width: size[0], Height: size[1]}); err != nil {
			t.Fatal(size, err)
		}
		value, err := m.Do(t.Context(), "resize-boundary", Request{Action: "frame", App: app.ID, MaxWidth: 320})
		if err != nil {
			t.Fatal("accepted client size cannot be previewed", size, err)
		}
		frame := value.(*FrameResult)
		if frame.NativeWidth != size[0] || frame.NativeHeight != size[1] || frame.Data == "" {
			t.Fatalf("wrong frame for %v: native=%dx%d", size, frame.NativeWidth, frame.NativeHeight)
		}
	}
}
