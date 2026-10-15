//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestDesktopIdentity(t *testing.T) {
	if os.Getenv("FEATHER_TEST_DESKTOP_IDENTITY") == "1" {
		if err := setDesktopIdentity(); err != nil {
			t.Fatal(err)
		}
		var id *uint16
		proc := windows.NewLazySystemDLL("shell32.dll").NewProc("GetCurrentProcessExplicitAppUserModelID")
		result, _, _ := proc.Call(uintptr(unsafe.Pointer(&id)))
		if int32(result) < 0 {
			t.Fatalf("read explicit shell identity: HRESULT 0x%x", result)
		}
		defer windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(id)))
		if got := windows.UTF16PtrToString(id); got != featherAppID {
			t.Fatalf("shell identity = %q, want %q", got, featherAppID)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDesktopIdentity$")
	cmd.Env = append(os.Environ(), "FEATHER_TEST_DESKTOP_IDENTITY=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("desktop identity: %v\n%s", err, output)
	}
}
