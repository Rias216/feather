//go:build windows

package tui

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

func terminalAnimationsEnabled() bool {
	const spiGetClientAreaAnimation = 0x1042
	var enabled int32
	query := windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW")
	ok, _, _ := query.Call(spiGetClientAreaAnimation, 0, uintptr(unsafe.Pointer(&enabled)), 0)
	return ok != 0 && enabled != 0
}
