//go:build windows

package apphost

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procCreateDesktop            = modUser32.NewProc("CreateDesktopW")
	procCloseDesktop             = modUser32.NewProc("CloseDesktop")
	procEnumDesktopWindows       = modUser32.NewProc("EnumDesktopWindows")
	procGetThreadDesktop         = modUser32.NewProc("GetThreadDesktop")
	procGetUserObjectInformation = modUser32.NewProc("GetUserObjectInformationW")
	procIsProcessInJob           = modKernel32.NewProc("IsProcessInJob")
)

var workerDesktops sync.Map // HWND -> desktop name

// A private desktop isolates UI, not filesystem/network permissions. A job
// owns the entire process tree, including launchers and secondary windows.
type privateDesktop struct {
	name    string
	handle  uintptr
	job     windows.Handle
	profile string // only the temporary profile generated for this launch
	once    sync.Once
}

func (d *privateDesktop) close() {
	if d == nil {
		return
	}
	d.once.Do(func() {
		workerDesktops.Range(func(key, value any) bool {
			if value == d.name {
				workerDesktops.Delete(key)
			}
			return true
		})
		if d.job != 0 {
			// Wait for the owned processes to release profile files before cleanup.
			_ = windows.TerminateJobObject(d.job, 1)
			deadline := time.Now().Add(2 * time.Second)
			for d.hasProcesses() && time.Now().Before(deadline) {
				time.Sleep(20 * time.Millisecond)
			}
			windows.CloseHandle(d.job) // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		}
		procCloseDesktop.Call(d.handle)
		if d.profile != "" {
			_ = os.RemoveAll(d.profile)
		}
	})
}

func (d *privateDesktop) hasProcesses() bool {
	// JOBOBJECT_BASIC_ACCOUNTING_INFORMATION (four LARGE_INTEGERs, four DWORDs).
	var accounting struct {
		Times                                 [4]int64
		PageFaults, Total, Active, Terminated uint32
	}
	err := windows.QueryInformationJobObject(d.job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&accounting)), uint32(unsafe.Sizeof(accounting)), nil)
	// A query failure must not authorize killing a potentially running app.
	return err != nil || accounting.Active != 0
}

func startHostedApp(path string, args []string, mode string) (*exec.Cmd, *privateDesktop, int, error) {
	if mode == "compatibility" {
		cmd := exec.Command(path, args...)
		if err := cmd.Start(); err != nil {
			return nil, nil, 0, err
		}
		go func() { _ = cmd.Wait() }()
		return cmd, nil, cmd.Process.Pid, nil
	}
	resolved, err := exec.LookPath(path)
	if err != nil {
		return nil, nil, 0, err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return nil, nil, 0, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, nil, 0, err
	}
	d := &privateDesktop{name: "Feather-" + hex.EncodeToString(nonce[:])}
	args, d.profile, err = privateLaunchArgs(resolved, args, mode)
	if err != nil {
		return nil, nil, 0, err
	}
	name, _ := windows.UTF16PtrFromString(d.name)
	d.handle, _, err = procCreateDesktop.Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, 0x01ff, 0)
	if d.handle == 0 {
		d.close()
		return nil, nil, 0, fmt.Errorf("create private desktop: %w", err)
	}
	d.job, err = windows.CreateJobObject(nil, nil)
	if err != nil {
		d.close()
		return nil, nil, 0, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(d.job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		d.close()
		return nil, nil, 0, err
	}
	commandLine := syscall.EscapeArg(resolved)
	for _, arg := range args {
		commandLine += " " + syscall.EscapeArg(arg)
	}
	line, err := windows.UTF16PtrFromString(commandLine)
	if err != nil {
		d.close()
		return nil, nil, 0, err
	}
	exe, _ := windows.UTF16PtrFromString(resolved)
	desktop, _ := windows.UTF16PtrFromString("WinSta0\\" + d.name)
	startup := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{})), Desktop: desktop}
	var process windows.ProcessInformation
	if err = windows.CreateProcess(exe, line, nil, nil, false, windows.CREATE_SUSPENDED, nil, nil, &startup, &process); err != nil {
		d.close()
		return nil, nil, 0, err
	}
	defer windows.CloseHandle(process.Thread)
	if err = windows.AssignProcessToJobObject(d.job, process.Process); err == nil {
		_, err = windows.ResumeThread(process.Thread)
	}
	if err != nil {
		windows.TerminateProcess(process.Process, 1)
		windows.CloseHandle(process.Process)
		d.close()
		return nil, nil, 0, err
	}
	go func() {
		windows.WaitForSingleObject(process.Process, windows.INFINITE)
		windows.CloseHandle(process.Process)
	}()
	return nil, d, int(process.ProcessId), nil
}

func (d *privateDesktop) findWindow() (nativeHandle, string, error) {
	var found nativeHandle
	var title string
	windowEnumeration.Lock()
	windowEnumeration.next++
	key := windowEnumeration.next
	windowEnumeration.visitors[key] = func(hwnd uintptr) uintptr {
		visible, _, _ := procIsWindowVisible.Call(hwnd)
		var bounds rect
		procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds)))
		if visible == 0 || bounds.Right < 50 || bounds.Bottom < 50 {
			return 1
		}
		// Only job members are owned, even if another process opens this desktop.
		process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(windowPID(nativeHandle(hwnd))))
		if err != nil {
			return 1
		}
		var member int32
		ok, _, _ := procIsProcessInJob.Call(uintptr(process), uintptr(d.job), uintptr(unsafe.Pointer(&member)))
		windows.CloseHandle(process)
		if ok == 0 || member == 0 {
			return 1
		}
		var text [1024]uint16
		procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
		found, title = nativeHandle(hwnd), windows.UTF16ToString(text[:])
		return 0
	}
	windowEnumeration.Unlock()
	defer func() { windowEnumeration.Lock(); delete(windowEnumeration.visitors, key); windowEnumeration.Unlock() }()
	procEnumDesktopWindows.Call(d.handle, windowEnumerationCallback, key)
	if found == 0 {
		return 0, "", fmt.Errorf("no window on private desktop yet")
	}
	return found, title, nil
}

// Workers join the target desktop before initializing UIA/GDI. Feather's own
// UI threads stay on the interactive desktop; we never call SwitchDesktop.
func windowDesktopName(hwnd uintptr) string {
	if name, ok := workerDesktops.Load(hwnd); ok {
		return name.(string)
	}
	tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	desktop, _, _ := procGetThreadDesktop.Call(tid)
	var name [256]uint16
	var size uint32
	if ok, _, _ := procGetUserObjectInformation.Call(desktop, 2, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Sizeof(name)), uintptr(unsafe.Pointer(&size))); ok != 0 {
		return windows.UTF16ToString(name[:])
	}
	return ""
}

func registerWorkerDesktop(hwnd uintptr, d *privateDesktop) {
	if d != nil {
		workerDesktops.Store(hwnd, d.name)
	}
}
