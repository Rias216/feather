//go:build windows

package apphost

import (
	"os"
	"syscall"
	"testing"
	"unsafe"
)

func TestInspectDiscord(t *testing.T) {
	if os.Getenv("FEATHER_INSPECT_WINDOWS") != "1" {
		t.Skip("opt-in desktop window diagnostic: set FEATHER_INSPECT_WINDOWS=1")
	}
	enumerateWindows(0, func(hwnd uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		var r rect
		procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		var winPID uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))
		lenRet, _, _ := procGetWindowTextLengthW.Call(hwnd)
		textLen := int(lenRet)
		buf := make([]uint16, textLen+1)
		procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(textLen+1))
		winTitle := syscall.UTF16ToString(buf)

		if winTitle != "" {
			t.Logf("window: hwnd=%d pid=%d vis=%d rect=%dx%d title=%q",
				hwnd, winPID, vis, r.Right-r.Left, r.Bottom-r.Top, winTitle)
		}
		return 1
	})
}
