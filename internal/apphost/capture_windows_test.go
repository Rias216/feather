//go:build windows

package apphost

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Exercise real GDI capture on a window owned by this test process, offscreen.
// No user application or existing document is involved.
func TestNativeCaptureRevisionAndCoordinates(t *testing.T) {
	if _, err := nativeHostExecutable(context.Background()); err != nil {
		t.Skip("build the native companion and set FEATHER_NATIVE_HOST to exercise capture")
	}
	// The renderer must pump messages while PrintWindow calls it from a worker.
	ready, done := make(chan uintptr, 1), make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		class, _ := syscall.UTF16PtrFromString("STATIC")
		text, _ := syscall.UTF16PtrFromString("Feather capture test")
		hwnd, _, _ := modUser32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(text)), wsPopup|wsVisible, ^uintptr(29999), ^uintptr(29999), 320, 160, 0, 0, 0, 0)
		ready <- hwnd
		if hwnd == 0 {
			return
		}
		defer modUser32.NewProc("DestroyWindow").Call(hwnd)
		type message struct {
			hwnd           uintptr
			msg            uint32
			wParam, lParam uintptr
			time           uint32
			pt             point
			private        uint32
		}
		var msg message
		for {
			ret, _, _ := modUser32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if ret == 0 || int32(ret) < 0 {
				return
			}
			modUser32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
			modUser32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		}
	}()
	hwnd := <-ready
	if hwnd == 0 {
		t.Fatal("cannot create native capture fixture")
	}
	defer func() {
		releaseUIA(hwnd)
		tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
		modUser32.NewProc("PostThreadMessageW").Call(tid, 0x12, 0, 0)
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("fixture thread failed to stop")
		}
	}()
	capture := newCaptureContext()
	defer capture.close()
	defer releaseUIA(hwnd)
	first, err := capture.captureFrame(hwnd, 70, 160, "")
	if err != nil {
		t.Fatal(err)
	}
	if first.Width != 160 || first.Height != 80 || first.NativeWidth != 320 || first.NativeHeight != 160 || first.Data == "" {
		t.Fatalf("scaled native frame = %+v", first)
	}
	raw, err := base64.StdEncoding.DecodeString(first.Data[len("data:image/jpeg;base64,"):])
	if err != nil {
		t.Fatal(err)
	}
	rendered, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	visible := false
	for y := 0; y < rendered.Bounds().Dy(); y++ {
		for x := 0; x < rendered.Bounds().Dx(); x++ {
			r, g, b, _ := rendered.At(x, y).RGBA()
			if r != 0 || g != 0 || b != 0 {
				visible = true
				break
			}
		}
		if visible {
			break
		}
	}
	if !visible {
		t.Fatal("preview contained only black pixels")
	}
	candidate := first
	var unchanged *FrameResult
	for attempt := 0; attempt < 5; attempt++ {
		unchanged, err = capture.captureFrame(hwnd, 70, 160, candidate.Revision)
		if err != nil {
			t.Fatal(err)
		}
		if unchanged.Unchanged {
			break
		}
		candidate = unchanged
	}
	if unchanged == nil || !unchanged.Unchanged || unchanged.Data != "" {
		t.Fatal("stable preview was not deduplicated")
	}
	fresh, err := capture.captureFrame(hwnd, 70, 160, "")
	if err != nil || fresh.Data == "" || fresh.Unchanged {
		t.Fatalf("new viewer received no pixels: %+v, %v", fresh, err)
	}
	// Explicit coordinates distinguish (0, 0) from a request without a target.
	m := &Manager{}
	inst := &instanceInternal{targetHWND: nativeHandle(hwnd)}
	if _, err := m.scopedClick(context.Background(), inst, Request{Coordinates: true}); err != nil {
		t.Fatalf("origin click: %v", err)
	}
}
