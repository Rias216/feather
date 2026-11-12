//go:build !windows

package apphost

import (
	"context"
	"fmt"
	"syscall"
)

type nativeHandle uintptr

func findWindow(pid int, title string) (nativeHandle, string, error) {
	return 0, "", fmt.Errorf("native window docking is supported on Windows")
}

type captureContext struct{}

func newCaptureContext() *captureContext {
	return &captureContext{}
}

func (c *captureContext) close() {}

func (c *captureContext) capture(h uintptr, quality int) (*FrameResult, error) {
	return nil, fmt.Errorf("native window capture is supported on Windows")
}

func (c *captureContext) captureOpts(h uintptr, quality, maxWidth int) (*FrameResult, error) {
	return c.capture(h, quality)
}

func (c *captureContext) captureFrame(h uintptr, quality, maxWidth int, revision string) (*FrameResult, error) {
	return c.capture(h, quality)
}

func (c *captureContext) captureFrameDelta(h uintptr, quality, maxWidth int, revision string, delta bool) (*FrameResult, error) {
	return c.capture(h, quality)
}

func (c *captureContext) captureFrameStreaming(h uintptr, quality, maxWidth int, revision string, delta, streaming bool) (*FrameResult, error) {
	return c.capture(h, quality)
}

func dockWindow(target, parent nativeHandle, x, y, w, h int) error {
	return fmt.Errorf("native window docking is supported on Windows")
}

func undockWindow(target nativeHandle) error {
	return nil
}

func syncWindowPos(target nativeHandle, x, y, w, h int, visible bool) error {
	return nil
}

func isolateWindow(h nativeHandle, parent nativeHandle) {}

func isWindowAlive(h nativeHandle, pid int) bool {
	return false
}

func closeWindow(h nativeHandle, pid int) {}

func inspectElements(ctx context.Context, h nativeHandle, pid int) ([]UIElement, error) {
	return nil, fmt.Errorf("UI Automation is supported on Windows")
}

func clickElement(ctx context.Context, h nativeHandle, pid int, elem UIElement) error {
	return fmt.Errorf("native UI interaction is supported on Windows")
}
func invokeElement(ctx context.Context, h nativeHandle, pid int, elem UIElement) (map[string]any, error) {
	return nil, clickElement(ctx, h, pid, elem)
}

func typeElement(ctx context.Context, h nativeHandle, pid int, elem UIElement, text string) error {
	return fmt.Errorf("native UI interaction is supported on Windows")
}

func typeDirect(h nativeHandle, text string) error {
	return fmt.Errorf("native direct typing is supported on Windows")
}

func sendWindowKey(h nativeHandle, key string) error {
	return fmt.Errorf("native key simulation is supported on Windows")
}

func sendWindowClick(h nativeHandle, x, y float64) error {
	return fmt.Errorf("native click simulation is supported on Windows")
}

func sendWindowMouse(nativeHandle, float64, float64, string, int) error {
	return fmt.Errorf("native mouse input requires Windows")
}

func sendWindowScroll(nativeHandle, float64, float64, int, bool) error {
	return fmt.Errorf("native scroll input requires Windows")
}

func execHideWindow() *syscall.SysProcAttr { return nil }

func sendWindowMouseMove(h nativeHandle, x, y float64) error {
	return fmt.Errorf("native mouse move simulation is supported on Windows")
}

func validateControlHandle(root nativeHandle, handle uintptr) error {
	return fmt.Errorf("native controls require Windows")
}
func windowPID(h nativeHandle) int      { return 0 }
func windowTitle(h nativeHandle) string { return "" }
func findLaunchedWindow(pid int, before map[nativeHandle]bool) (nativeHandle, string, error) {
	return findWindow(pid, "")
}
func windowHandles() map[nativeHandle]bool { return nil }
func postWindowClose(h nativeHandle)       {}

func activeWindow(root nativeHandle) nativeHandle { return root }
