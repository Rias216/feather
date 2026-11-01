//go:build windows

package apphost

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unsafe"
)

// Keep a drag on the child that received its press, even when it crosses other
// controls. All messages stay on this app's desktop; no global pointer input.
type pointerContext struct {
	mu           sync.Mutex
	root, target uintptr
	button       string
	pt           point
	geometry     *desktopGesture
}

func pointerMessages(button string) (down, up, double, mask uintptr, err error) {
	switch strings.ToLower(button) {
	case "", "left":
		return wmLButtonDown, wmLButtonUp, wmLButtonDblClk, mkLButton, nil
	case "right":
		return wmRButtonDown, wmRButtonUp, 0x0206, 2, nil
	case "middle":
		return wmMButtonDown, wmMButtonUp, 0x0209, 16, nil
	}
	return 0, 0, 0, 0, errors.New("pointer button must be left, right or middle")
}

func postPointer(target, message, mask uintptr, pt point) error {
	lp := uintptr(uint16(pt.X)) | uintptr(uint16(pt.Y))<<16
	if ok, _, err := procPostMessageW.Call(target, message, mask, lp); ok == 0 {
		return fmt.Errorf("pointer message rejected: %w", err)
	}
	return nil
}

func (p *pointerContext) release() error {
	if p.target == 0 {
		return nil
	}
	if p.geometry != nil {
		p.geometry = nil
		p.root, p.target, p.button = 0, 0, ""
		return nil
	}
	_, up, _, _, _ := pointerMessages(p.button)
	err := postPointer(p.target, up, 0, p.pt)
	p.root, p.target, p.button = 0, 0, ""
	return err
}

func (p *pointerContext) cancel() {
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.release()
}

func (p *pointerContext) send(root nativeHandle, req Request) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if req.Phase == "cancel" {
		return p.release()
	}
	hwnd := uintptr(activeWindow(root))
	if req.Phase != "down" && req.Phase != "move" && req.Phase != "up" {
		return errors.New("pointer phase must be down, move, up or cancel")
	}
	if p.target != 0 && hwnd != p.root {
		_ = p.release()
		return errors.New("app surface changed during pointer gesture")
	}
	if err := validateMousePoint(hwnd, req.X, req.Y); err != nil {
		return err
	}
	if req.Phase == "down" {
		desktopActivatePoint(hwnd, req.X, req.Y)
		if p.target != 0 {
			return errors.New("pointer gesture already active")
		}
		if gesture := beginDesktopGesture(hwnd, req); gesture != nil {
			p.root, p.target, p.geometry = hwnd, gesture.window, gesture
			return nil
		}
		down, _, double, mask, err := pointerMessages(req.Button)
		if err != nil {
			return err
		}
		target, pt := childAtPoint(hwnd, req.X, req.Y)
		// Focus is established only at the press; moves and releases never wait
		// on an application's synchronous focus handling.
		sendTimeout(target, wmSetFocus, 0, 0, 100)
		if req.Clicks >= 2 {
			down = double
		}
		p.root, p.target, p.button, p.pt = hwnd, target, req.Button, pt
		if err := postPointer(target, down, mask, pt); err != nil {
			_ = p.release()
			return err
		}
		return nil
	}
	if p.target == 0 {
		return errors.New("no pointer gesture active")
	}
	if p.geometry != nil {
		err := p.geometry.update(req)
		if req.Phase == "up" || err != nil {
			_ = p.release()
		}
		return err
	}
	pt := point{X: int32(req.X), Y: int32(req.Y)}
	procMapWindowPoints.Call(hwnd, p.target, uintptr(unsafe.Pointer(&pt)), 1)
	p.pt = pt
	if req.Phase == "up" {
		return p.release()
	}
	_, _, _, mask, _ := pointerMessages(p.button)
	return postPointer(p.target, wmMouseMove, mask, pt)
}

// A private worker processes the complete path, optionally as brush stamps.
// Keep a release target so a deadline-killed worker cannot leave a drag held.
func (p *pointerContext) stroke(ctx context.Context, root nativeHandle, req Request) error {
	if err := validateStroke(req); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.target != 0 {
		return errors.New("pointer gesture already active")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	hwnd := uintptr(activeWindow(root))
	for _, pt := range req.Points {
		if err := validateMousePoint(hwnd, pt[0], pt[1]); err != nil {
			return err
		}
	}
	first := req.Points[0]
	desktopActivatePoint(hwnd, first[0], first[1])
	p.root = hwnd
	p.target, p.pt = childAtPoint(hwnd, first[0], first[1])
	p.button = req.Button
	_, err := uiaCall(ctx, "stroke", map[string]any{"hwnd": hwnd, "points": req.Points, "button": req.Button, "stamp": req.Stamp, "spacing": req.Spacing})
	if err != nil {
		_ = p.release()
	} else {
		p.root, p.target, p.button = 0, 0, ""
	}
	return err
}
func sendWindowWheel(root nativeHandle, x, y float64, amount int, horizontal bool) error {
	hwnd := uintptr(activeWindow(root))
	if err := validateMousePoint(hwnd, x, y); err != nil {
		return err
	}
	if amount < -32768 || amount > 32767 {
		return errors.New("wheel delta exceeds native range")
	}
	target, pt := childAtPoint(hwnd, x, y)
	procMapWindowPoints.Call(target, 0, uintptr(unsafe.Pointer(&pt)), 1)
	message := uintptr(wmMouseWheel)
	if horizontal {
		message = wmMouseHWheel
	}
	return postPointer(target, message, uintptr(uint16(int16(amount)))<<16, pt)
}

func resizeWindowClient(root nativeHandle, width, height int) error {
	if width < 64 || height < 64 || width > 4096 || height > 4096 {
		return errors.New("app client size must be between 64 and 4096 pixels")
	}
	if activeWindow(root) != root {
		return errors.New("close the app dialog before fitting its window")
	}
	var outer, client rect
	if ok, _, _ := procGetWindowRect.Call(uintptr(root), uintptr(unsafe.Pointer(&outer))); ok == 0 {
		return errors.New("app bounds unavailable")
	}
	if ok, _, _ := procGetClientRect.Call(uintptr(root), uintptr(unsafe.Pointer(&client))); ok == 0 {
		return errors.New("app client unavailable")
	}
	w := width + int(outer.Right-outer.Left-client.Right)
	h := height + int(outer.Bottom-outer.Top-client.Bottom)
	// Keep the app's private/offscreen position and avoid activating its window.
	if ok, _, err := procSetWindowPos.Call(uintptr(root), 0, 0, 0, uintptr(w), uintptr(h), 0x0002|0x0004|0x0010); ok == 0 {
		return fmt.Errorf("app resize rejected: %w", err)
	}
	return nil
}
