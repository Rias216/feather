//go:build windows

package main

import (
	"fmt"
	"log"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Match the resident native worker. This is an explicit Windows shell identity;
// Task Manager still controls its own process grouping independently.
const featherAppID = "Rias216.Feather"

func initializeDesktopIdentity() {
	if err := setDesktopIdentity(); err != nil {
		log.Printf("feather: desktop identity unavailable: %v", err)
	}
}

func setDesktopIdentity() error {
	id, err := windows.UTF16PtrFromString(featherAppID)
	if err != nil {
		return err
	}
	proc := windows.NewLazySystemDLL("shell32.dll").NewProc("SetCurrentProcessExplicitAppUserModelID")
	result, _, _ := proc.Call(uintptr(unsafe.Pointer(id)))
	runtime.KeepAlive(id)
	if int32(result) < 0 {
		return fmt.Errorf("SetCurrentProcessExplicitAppUserModelID: HRESULT 0x%08x", uint32(result))
	}
	return nil
}
