//go:build windows

package apphost

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"
)

func startDesktopFixture(t *testing.T, args ...string) *exec.Cmd {
	t.Helper()
	path := os.Getenv("FEATHER_LAB_FIXTURE")
	if path == "" {
		t.Skip("set FEATHER_LAB_FIXTURE to the compiled scripts/fixtures/app-lab.cpp")
	}
	cmd := exec.Command(path, args...)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd
}

func desktopFixtureWindow(t *testing.T, pid int, title string) nativeHandle {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if hwnd, _, err := findWindow(pid, title); err == nil {
			return hwnd
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("desktop fixture window did not appear")
	return 0
}

func TestPrivateDesktopAccessIsBlocked(t *testing.T) {
	cmd := startDesktopFixture(t)
	hwnd := desktopFixtureWindow(t, cmd.Process.Pid, "App Lab C++ fixture")
	var original rect
	procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&original)))
	originalStyle, _, _ := procGetWindowLongW.Call(uintptr(hwnd), uintptr(gwlExStyle))
	m := NewManager()
	defer m.Close()
	m.Register("agent", "agent")
	for _, req := range []Request{
		{Action: "attach", Target: fmt.Sprint(cmd.Process.Pid)},
		{Action: "launch", Path: cmd.Path, Mode: "desktop"},
		{Action: "launch", Path: cmd.Path, Mode: "compatibility"},
	} {
		if _, err := m.Do(t.Context(), "agent", req); err == nil {
			t.Fatal("non-isolated access succeeded", req)
		}
		if _, _, _, err := startHostedApp(cmd.Path, nil, "desktop"); err == nil {
			t.Fatal("native launcher allowed an unrestricted desktop")
		}
	}
	var unchanged rect
	procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&unchanged)))
	style, _, _ := procGetWindowLongW.Call(uintptr(hwnd), uintptr(gwlExStyle))
	if original != unchanged || originalStyle != style || !isWindowAlive(hwnd, cmd.Process.Pid) || len(m.Instances()) != 0 {
		t.Fatal("rejected request changed the desktop window")
	}
}

func TestPrivateLaunchLeavesDesktopProcessAlone(t *testing.T) {
	personal := startDesktopFixture(t, "--handoff")
	desktopFixtureWindow(t, personal.Process.Pid, "App Lab C++ fixture")
	m := NewManager()
	defer m.Close()
	m.Register("agent", "agent")
	value, err := m.Do(t.Context(), "agent", Request{Action: "launch", Path: personal.Path})
	if err != nil {
		t.Fatal(err)
	}
	lab := value.(Instance)
	if lab.PID == personal.Process.Pid || lab.Mode != "isolated" || lab.Isolation == nil || lab.Isolation.Boundary != "private-desktop" || windowHandles()[nativeHandle(lab.HWND)] {
		t.Fatal("launch reused the desktop process or escaped isolation", lab)
	}
	hwnd := desktopFixtureWindow(t, personal.Process.Pid, "App Lab replacement")
	m.Revoke("agent")
	var bounds rect
	procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&bounds)))
	style, _, _ := procGetWindowLongW.Call(uintptr(hwnd), uintptr(gwlExStyle))
	if !isWindowAlive(hwnd, personal.Process.Pid) || bounds.Left < 0 || bounds.Top < 0 || style&wsExToolWindow != 0 {
		t.Fatal("isolated launch or cleanup adopted the existing desktop process")
	}
}
