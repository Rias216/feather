//go:build windows

package apphost

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestNativeWindowEnumerationDoesNotExhaustCallbacks(t *testing.T) {
	for i := 0; i < 1200; i++ {
		enumerateWindows(0, func(uintptr) uintptr { return 0 })
	}
	windowEnumeration.Lock()
	defer windowEnumeration.Unlock()
	if len(windowEnumeration.visitors) != 0 {
		t.Fatal("enumeration retained completed visitors")
	}
}

func TestNativeReferencesUnicodeAndOwnership(t *testing.T) {
	if os.Getenv("FEATHER_SMOKE") != "1" {
		t.Skip("set FEATHER_SMOKE=1")
	}
	m := NewManager()
	defer m.Close()
	m.Register("native-reliability", "tester")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	launch := func() Instance {
		res, err := m.Do(ctx, "native-reliability", Request{Action: "launch", Path: "notepad.exe"})
		if err != nil {
			t.Fatal(err)
		}
		return res.(Instance)
	}
	one, two := launch(), launch()
	inspect := func(app string) []UIElement {
		res, err := m.Do(ctx, "native-reliability", Request{Action: "inspect", App: app})
		if err != nil {
			t.Fatal(err)
		}
		return res.(map[string]any)["elements"].([]UIElement)
	}
	edit := func(elements []UIElement) UIElement {
		for _, e := range elements {
			if e.Type == "Edit" || strings.Contains(strings.ToLower(e.Class), "edit") {
				return e
			}
		}
		t.Fatal("no native edit")
		return UIElement{}
	}
	a, b := edit(inspect(one.ID)), edit(inspect(two.ID))
	root := inspect(one.ID)[0]
	if _, err := m.Do(ctx, "native-reliability", Request{Action: "type", App: one.ID, Ref: root.Ref, Text: "accidental window rename"}); err == nil {
		t.Fatal("typing into a non-edit window was accepted")
	}
	m.Register("other-native-agent", "other tester")
	if _, err := m.Do(ctx, "other-native-agent", Request{Action: "attach", Target: fmt.Sprint(one.PID)}); err == nil {
		t.Fatal("another agent attached an already controlled window")
	}
	const text = "Feather — Zażółć gęślą jaźń 🪶 日本語"
	if _, err := m.Do(ctx, "native-reliability", Request{Action: "type", App: one.ID, Ref: a.Ref, Text: text}); err != nil {
		t.Fatal(err)
	}
	get := func(ref string) string {
		res, err := m.Do(ctx, "native-reliability", Request{Action: "get", App: one.ID, Ref: ref})
		if err != nil {
			t.Fatal(err)
		}
		return str(res.(map[string]any)["value"])
	}
	if got := get(a.Ref); got != text {
		t.Fatalf("Unicode readback = %q", got)
	}
	if _, err := m.Do(ctx, "native-reliability", Request{Action: "type", App: one.ID, Handle: b.Handle, Text: "wrong app"}); err == nil {
		t.Fatal("foreign app handle accepted")
	}
	res, err := m.Do(ctx, "native-reliability", Request{Action: "inspect", App: one.ID, MaxElements: 1})
	if err != nil || !boolValue(res.(map[string]any)["truncated"]) {
		t.Fatalf("bounded inspect: %v %v", res, err)
	}
	start := time.Now()
	if _, err := m.Do(ctx, "native-reliability", Request{Action: "wait", App: one.ID, ElementID: "nonexistent-feather-control", TimeoutMs: 40}); err == nil {
		t.Fatal("wait unexpectedly found missing control")
	}
	if time.Since(start) > time.Second {
		t.Fatal("wait ignored requested timeout")
	}
	// Simulate recycling a provider worker after a hang. Old references must never
	// silently retarget a similarly named element or fall back to old pixels.
	releaseUIA(one.HWND)
	if _, err := m.Do(ctx, "native-reliability", Request{Action: "type", App: one.ID, Ref: a.Ref, Text: "stale write"}); err == nil {
		t.Fatal("stale ref accepted after worker restart")
	}
	current := edit(inspect(one.ID))
	if got := get(current.Ref); got != text {
		t.Fatalf("stale action changed text: %q", got)
	}
	t.Log("verified Unicode, bounded inspection, timeout, stale refs and foreign HWND rejection")
}

func TestNativeAttachedWindowSurvivesCleanup(t *testing.T) {
	if os.Getenv("FEATHER_SMOKE") != "1" {
		t.Skip("set FEATHER_SMOKE=1")
	}
	before := windowHandles()
	cmd := exec.Command("notepad.exe")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	var hwnd nativeHandle
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for hwnd == 0 {
		hwnd, _, _ = findLaunchedWindow(cmd.Process.Pid, "notepad.exe", before)
		if hwnd != 0 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
	var original rect
	procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&original)))
	m := NewManager()
	defer m.Close()
	m.Register("attached-lifecycle", "tester")
	if _, err := m.Do(ctx, "attached-lifecycle", Request{Action: "attach", Target: fmt.Sprint(windowPID(hwnd))}); err != nil {
		t.Fatal(err)
	}
	m.Revoke("attached-lifecycle")
	if !isWindowAlive(hwnd, cmd.Process.Pid) {
		t.Fatal("session cleanup closed an attached application")
	}
	var restored rect
	procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&restored)))
	if original != restored {
		t.Fatalf("window bounds changed: before=%+v after=%+v", original, restored)
	}
}
