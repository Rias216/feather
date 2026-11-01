//go:build windows

package apphost

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Exercise real GDI capture on a window owned by this test process, offscreen.
// No user application or existing document is involved.
func captureTestWindow(t testing.TB, width, height int) uintptr {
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
		hwnd, _, _ := modUser32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(text)), wsPopup|wsVisible, ^uintptr(29999), ^uintptr(29999), uintptr(width), uintptr(height), 0, 0, 0, 0)
		modUser32.NewProc("UpdateWindow").Call(hwnd)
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
	t.Cleanup(func() {
		releaseUIA(hwnd)
		tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
		modUser32.NewProc("PostThreadMessageW").Call(tid, 0x12, 0, 0)
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("fixture thread failed to stop")
		}
	})
	return hwnd
}

func decodeCapture(t testing.TB, frame *FrameResult) image.Image {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(frame.Data[strings.Index(frame.Data, ",")+1:])
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(frame.Data, "data:image/png;") {
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				_, _, _, alpha := img.At(x, y).RGBA()
				if alpha != 0xffff {
					t.Fatalf("GDI preview pixel (%d,%d) became transparent: %d", x, y, alpha)
				}
			}
		}
	}
	return img
}

func setCaptureText(hwnd uintptr, text string) {
	value, _ := syscall.UTF16PtrFromString(text)
	procSendMessageW.Call(hwnd, 0x000c, 0, uintptr(unsafe.Pointer(value)))
	modUser32.NewProc("RedrawWindow").Call(hwnd, 0, 0, 0x0105) // invalidate, erase, update now
}

func TestNativeCaptureLosslessPatches(t *testing.T) {
	hwnd := captureTestWindow(t, 1280, 720)
	c := newCaptureContext()
	defer c.close()
	for _, width := range []int{1280, 640} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			first, err := c.captureFrameDelta(hwnd, 90, width, "", true)
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(time.Second)
			for {
				r, g, b, _ := decodeCapture(t, first).At(0, first.Height-1).RGBA()
				if r+g+b > 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("fixture did not paint its background")
				}
				first, err = c.captureFrameDelta(hwnd, 90, width, "", true)
				if err != nil {
					t.Fatal(err)
				}
			}
			if !strings.HasPrefix(first.Data, "data:image/png;") || first.Patch != nil {
				t.Fatal("expected complete lossless base")
			}
			canvas := image.NewRGBA(image.Rect(0, 0, first.Width, first.Height))
			draw.Draw(canvas, canvas.Bounds(), decodeCapture(t, first), image.Point{}, draw.Src)
			revision := first.Revision
			verified := 0
			for step := 0; step < 4; step++ {
				setCaptureText(hwnd, fmt.Sprintf("Changed text %d, sample %d: red green blue", step, width))
				frame, err := c.captureFrameDelta(hwnd, 90, width, revision, true)
				// Offscreen GDI providers can finish invalidation after WM_SETTEXT.
				deadline := time.Now().Add(time.Second)
				for err == nil && frame.Unchanged && time.Now().Before(deadline) {
					frame, err = c.captureFrameDelta(hwnd, 90, width, revision, true)
				}
				if err != nil {
					t.Fatal(err)
				}
				p := frame.Patch
				if p == nil || p.BaseRevision != revision || p.Width*p.Height >= frame.Width*frame.Height/2 {
					t.Fatalf("missing bounded patch at step %d: %+v; unchanged=%v, dims=%dx%d, revision=%s -> %s", step, p, frame.Unchanged, frame.Width, frame.Height, revision, frame.Revision)
				}
				patch := decodeCapture(t, frame)
				draw.Draw(canvas, image.Rect(p.X, p.Y, p.X+p.Width, p.Y+p.Height), patch, image.Point{}, draw.Src)
				full, err := c.captureFrameDelta(hwnd, 90, width, "", true)
				if err != nil || full.Patch != nil || full.Unchanged {
					t.Fatalf("new viewer did not receive a full frame: %v", err)
				}
				want := image.NewRGBA(canvas.Bounds())
				draw.Draw(want, want.Bounds(), decodeCapture(t, full), image.Point{}, draw.Src)
				if full.Revision == frame.Revision {
					if !bytes.Equal(canvas.Pix, want.Pix) {
						t.Fatal("patch reconstruction differs from full PNG pixels at the same revision")
					}
					verified++
				} else {
					// The provider completed another paint between the two captures.
					draw.Draw(canvas, canvas.Bounds(), want, image.Point{}, draw.Src)
				}
				revision = full.Revision
			}
			if verified < 2 {
				t.Fatal("insufficient stable snapshots to verify exact patch reconstruction")
			}
			idle, err := c.captureFrameDelta(hwnd, 90, width, revision, true)
			deadline = time.Now().Add(time.Second)
			for err == nil && !idle.Unchanged && time.Now().Before(deadline) {
				idle, err = c.captureFrameDelta(hwnd, 90, width, idle.Revision, true)
			}
			if err != nil || !idle.Unchanged || idle.Data != "" || idle.Patch != nil {
				t.Fatalf("unchanged frame sent pixels: %+v, %v", idle, err)
			}
			setCaptureText(hwnd, "Stale viewer must recover")
			stale, err := c.captureFrameDelta(hwnd, 90, width, "wrong-base", true)
			if err != nil || stale.Patch != nil || stale.Data == "" {
				t.Fatalf("stale viewer did not recover: %v", err)
			}
			releaseCapture(hwnd)
			restarted, err := c.captureFrameDelta(hwnd, 90, width, stale.Revision, true)
			if err != nil || restarted.Patch != nil || restarted.Data == "" || restarted.Revision == stale.Revision {
				t.Fatalf("worker restart did not reset base: %v", err)
			}
		})
	}
}

func BenchmarkNativePreview(b *testing.B) {
	hwnd := captureTestWindow(b, 1280, 720)
	c := newCaptureContext()
	defer c.close()
	for _, patches := range []bool{false, true} {
		for _, changing := range []bool{false, true} {
			b.Run(fmt.Sprintf("patches=%t/changing=%t", patches, changing), func(b *testing.B) {
				frame, err := c.captureFrameDelta(hwnd, 90, 1280, "", patches)
				if err != nil {
					b.Fatal(err)
				}
				var sent, captureMs, workMs float64
				revision := frame.Revision
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if changing {
						setCaptureText(hwnd, fmt.Sprintf("Animation frame %08d", i))
					}
					frame, err = c.captureFrameDelta(hwnd, 90, 1280, revision, patches)
					if err != nil {
						b.Fatal(err)
					}
					revision = frame.Revision
					sent += float64(len(frame.Data))
					captureMs += frame.CaptureMs
					workMs += frame.WorkMs
				}
				b.ReportMetric(sent/float64(b.N), "wire-B/frame")
				b.ReportMetric(captureMs/float64(b.N), "capture-ms/frame")
				b.ReportMetric(workMs/float64(b.N), "work-ms/frame")
			})
		}
	}
}

func TestNativePreviewHighColorFallback(t *testing.T) {
	hwnd := captureTestWindow(t, 1280, 720)
	pixels := make([]uint32, 1280*720)
	var random uint32 = 12345
	for i := range pixels {
		random = random*1664525 + 1013904223
		pixels[i] = random & 0xffffff
	}
	bitmap, _, _ := modGdi32.NewProc("CreateBitmap").Call(1280, 720, 1, 32, uintptr(unsafe.Pointer(&pixels[0])))
	if bitmap == 0 {
		t.Fatal("create high-color fixture")
	}
	procSetWindowLongW.Call(hwnd, uintptr(gwlStyle), wsPopup|wsVisible|0x0e) // SS_BITMAP
	procSendMessageW.Call(hwnd, 0x172, 0, bitmap)                            // STM_SETIMAGE
	defer func() { procSendMessageW.Call(hwnd, 0x172, 0, 0); modGdi32.NewProc("DeleteObject").Call(bitmap) }()
	c := newCaptureContext()
	defer c.close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		frame, err := c.captureFrameDelta(hwnd, 90, 1280, "", true)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(frame.Data, "data:image/jpeg;") {
			if frame.Patch != nil || frame.Width != 1280 || frame.Height != 720 {
				t.Fatal("invalid photo frame")
			}
			decodeCapture(t, frame)
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("high-color preview did not use bounded JPEG fallback")
		}
	}
}

func TestNativeCaptureResizesReuseGDIHandles(t *testing.T) {
	hwnd := captureTestWindow(t, 1280, 720)
	c := newCaptureContext()
	defer c.close()
	if _, err := c.captureFrameDelta(hwnd, 90, 640, "", true); err != nil {
		t.Fatal(err)
	}
	worker := hostFor(hwnd, "capture")
	process, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(worker.cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(process)
	count := func() uintptr {
		value, _, _ := modUser32.NewProc("GetGuiResources").Call(uintptr(process), 0)
		if value == 0 {
			t.Fatal("native worker returned no GDI resource count")
		}
		return value
	}
	before := count()
	for i := 0; i < 20; i++ {
		if _, err := c.captureFrameDelta(hwnd, 90, 500+i*10, "", true); err != nil {
			t.Fatal(err)
		}
	}
	if after := count(); after > before+2 {
		t.Fatalf("resize leaked GDI objects: %d -> %d", before, after)
	}
}

func TestNativeCaptureRevisionAndCoordinates(t *testing.T) {
	hwnd := captureTestWindow(t, 320, 160)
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
