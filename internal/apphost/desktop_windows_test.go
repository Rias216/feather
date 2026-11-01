//go:build windows

package apphost

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestPrivateDesktopLab(t *testing.T) {
	path := os.Getenv("FEATHER_LAB_FIXTURE")
	if path == "" {
		t.Skip("set FEATHER_LAB_FIXTURE to the compiled scripts/fixtures/app-lab.cpp")
	}
	pointerObserver := observeSystemPointer(t)
	m := NewManager()
	defer m.Close()
	m.Register("lab", "C++ tester")
	m.Register("other", "other agent")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	action := func(req Request) any {
		t.Helper()
		value, err := m.Do(ctx, "lab", req)
		if err != nil {
			t.Fatal(req.Action, err)
		}
		return value
	}
	first := action(Request{Action: "launch", Path: path}).(Instance)
	second := action(Request{Action: "launch", Path: path}).(Instance)
	if first.Mode != "isolated" || first.Desktop == "" || first.Desktop == second.Desktop {
		t.Fatal("apps don't have independent desktops", first, second)
	}
	if windowHandles()[nativeHandle(first.HWND)] || windowHandles()[nativeHandle(second.HWND)] {
		t.Fatal("private windows leaked onto interactive desktop/taskbar")
	}
	snapshotPath := filepath.Join(t.TempDir(), "snapshot.png")
	snapshot := action(Request{Action: "snapshot", App: first.ID, Query: "Apply", Interactive: true, Path: snapshotPath}).(map[string]any)
	if snapshot["app"] != first.ID || snapshot["matched"] != 1 || !strings.Contains(snapshot["text"].(string), "Apply") || snapshot["screenshotError"] != nil {
		t.Fatalf("combined snapshot failed: %+v", snapshot)
	}
	if data, err := os.ReadFile(snapshotPath); err != nil || len(data) < 8 || string(data[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Fatalf("snapshot did not save PNG: %v", err)
	}
	blockedDirectory := filepath.Join(t.TempDir(), "file-not-directory")
	if err := os.WriteFile(blockedDirectory, []byte("blocks screenshot directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	partial := action(Request{Action: "snapshot", App: first.ID, Path: filepath.Join(blockedDirectory, "image.png")}).(map[string]any)
	if partial["screenshotError"] == nil || partial["text"] == "" {
		t.Fatalf("lost text on screenshot failure: %+v", partial)
	}
	if _, err := m.Do(ctx, "other", Request{Action: "get", App: first.ID}); err == nil {
		t.Fatal("cross-owner access succeeded")
	}
	for _, req := range []Request{{Action: "dock", App: first.ID}, {Action: "detach", App: first.ID}} {
		if _, err := m.Do(ctx, "lab", req); err == nil {
			t.Fatal("private desktop escaped via", req.Action)
		}
	}
	if _, err := m.Do(ctx, "lab", Request{Action: "launch", Path: path, Mode: "sandbox"}); err == nil {
		t.Fatal("unknown mode accepted")
	}
	inspect := func(app string) []UIElement {
		return action(Request{Action: "inspect", App: app}).(map[string]any)["elements"].([]UIElement)
	}
	find := func(app, name string) UIElement {
		t.Helper()
		for _, e := range inspect(app) {
			if e.ID == name || e.Name == name {
				return e
			}
		}
		t.Fatal("missing", name)
		return UIElement{}
	}
	edit := find(first.ID, "101")
	const text = "Hello C++ — Zażółć 世界"
	action(Request{Action: "type", App: first.ID, Ref: edit.Ref, Text: text})
	if got := action(Request{Action: "get", App: first.ID, Ref: edit.Ref}).(map[string]any)["value"]; got != text {
		t.Fatal("text", got)
	}
	apply := find(first.ID, "Apply")
	action(Request{Action: "click", App: first.ID, Ref: apply.Ref})
	if got := find(first.ID, "104").Name; got != "Applied 1: "+text {
		t.Fatal("button invoked incorrectly", got)
	}
	procGetCursorPos := modUser32.NewProc("GetPhysicalCursorPos")
	var before, after point
	type inputInfo struct{ Size, Tick uint32 }
	beforeInput, afterInput := inputInfo{Size: 8}, inputInfo{Size: 8}
	inputInfoProc := modUser32.NewProc("GetLastInputInfo")
	pointerObserver.flush(t)
	physicalBefore, injectedBefore := pointerObserver.physical.Load(), pointerObserver.injected.Load()
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&before)))
	inputInfoProc.Call(uintptr(unsafe.Pointer(&beforeInput)))
	action(Request{Action: "move", App: first.ID, X: 230, Y: 190})
	if _, err := m.Do(ctx, "lab", Request{Action: "move", App: first.ID, X: -1, Y: 0}); err == nil {
		t.Fatal("out-of-bounds pointer input accepted")
	}
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&after)))
	pointerObserver.flush(t)
	if before != after {
		pointerObserver.awaitInput(t, physicalBefore, injectedBefore)
	}
	inputInfoProc.Call(uintptr(unsafe.Pointer(&afterInput)))
	if pointerObserver.injected.Load() != injectedBefore {
		t.Fatal("global input was injected during app pointer actions")
	}
	if before != after && beforeInput.Tick == afterInput.Tick && pointerObserver.physical.Load() == physicalBefore {
		t.Fatal("virtual pointer moved the system cursor", before, after)
	}
	list := action(Request{Action: "list"}).([]Instance)
	for _, app := range list {
		if app.ID == first.ID && (app.Cursor == nil || app.Cursor.X != 230) {
			t.Fatal("pointer missing from metadata")
		}
		if app.ID == second.ID && app.Cursor != nil {
			t.Fatal("pointer leaked to another instance")
		}
	}
	artifacts := os.Getenv("FEATHER_LAB_ARTIFACTS")
	if artifacts != "" {
		action(Request{Action: "screenshot", App: first.ID, Path: filepath.Join(artifacts, "cpp-applied.png")})
	}
	open := find(first.ID, "Open dialog")
	// Coordinate button messages are asynchronous so modal loops cannot block
	// a synchronous BM_CLICK request indefinitely.
	action(Request{Action: "click", App: first.ID, Coordinates: true, X: float64(open.X + open.Width/2), Y: float64(open.Y + open.Height/2)})
	action(Request{Action: "wait", App: first.ID, ElementID: "OK", TimeoutMs: 5000})
	if artifacts != "" {
		action(Request{Action: "screenshot", App: first.ID, Path: filepath.Join(artifacts, "cpp-dialog.png")})
	}
	ok := find(first.ID, "OK")
	action(Request{Action: "click", App: first.ID, Ref: ok.Ref})
	action(Request{Action: "close", App: first.ID})
	deadline := time.Now().Add(3 * time.Second)
	for isWindowAlive(nativeHandle(first.HWND), first.PID) && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if isWindowAlive(nativeHandle(first.HWND), first.PID) {
		t.Fatal("job cleanup left the app alive")
	}
	if !isWindowAlive(nativeHandle(second.HWND), second.PID) {
		t.Fatal("cleanup killed another desktop's app")
	}
	child := action(Request{Action: "launch", Path: path, Args: []string{"--spawn-child"}}).(Instance)
	if windowHandles()[nativeHandle(child.HWND)] {
		t.Fatal("launcher child escaped private desktop")
	}
	action(Request{Action: "close", App: child.ID})
	deadline = time.Now().Add(3 * time.Second)
	for isWindowAlive(nativeHandle(child.HWND), child.PID) && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	if isWindowAlive(nativeHandle(child.HWND), child.PID) {
		t.Fatal("job left a launcher's child process alive")
	}
	if _, err := m.Do(ctx, "lab", Request{Action: "launch", Path: path, Args: []string{"--no-window"}, TimeoutMs: 250}); err == nil {
		t.Fatal("windowless launch did not fail")
	}
	for _, mode := range []string{"desktop", "compatibility"} {
		if _, err := m.Do(ctx, "lab", Request{Action: "launch", Path: path, Mode: mode}); err == nil {
			t.Fatal("non-isolated launch succeeded", mode)
		}
	}
	t.Log("PASS: private desktops, no interactive/taskbar windows, owner boundaries, C++ Unicode edit/apply, pointer independence, modal capture, job cleanup")
}

func TestPrivateCalculatorInput(t *testing.T) {
	if os.Getenv("FEATHER_LAB_FIXTURE") == "" {
		t.Skip("live App Lab test")
	}
	m := NewManager()
	defer m.Close()
	m.Register("calc-lab", "tester")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := m.Do(ctx, "calc-lab", Request{Action: "launch", Path: "calc.exe"})
	if err != nil {
		t.Fatal(err)
	}
	app := res.(Instance)
	res, err = m.Do(ctx, "calc-lab", Request{Action: "inspect", App: app.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.(map[string]any)["elements"].([]UIElement) {
		if e.Name == "7" && e.Type == "Button" {
			t.Logf("7 control: handle=%d class=%s nativeclass=%s", e.Handle, e.Class, controlClass(e.Handle))
			_, err = m.Do(ctx, "calc-lab", Request{Action: "click", App: app.ID, Coordinates: true, X: float64(e.X + e.Width/2), Y: float64(e.Y + e.Height/2)})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	_, err = m.Do(ctx, "calc-lab", Request{Action: "wait", App: app.ID, ElementID: "7", TimeoutMs: 3000})
	if err != nil && !strings.Contains(err.Error(), "ambiguous") {
		t.Fatal(err)
	}
	res, err = m.Do(ctx, "calc-lab", Request{Action: "inspect", App: app.ID})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range res.(map[string]any)["elements"].([]UIElement) {
		if e.Type == "Text" && e.Name == "7" {
			found = true
		}
	}
	if !found {
		t.Fatal("calculator input did not update display", fmt.Sprint(res))
	}
	if dir := os.Getenv("FEATHER_LAB_ARTIFACTS"); dir != "" {
		_, err = m.Do(ctx, "calc-lab", Request{Action: "screenshot", App: app.ID, Path: filepath.Join(dir, "calculator-private.png")})
		if err != nil {
			t.Fatal(err)
		}
	}
}
