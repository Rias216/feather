//go:build windows

package apphost

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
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

var workerDesktops sync.Map  // HWND -> *privateDesktop
var desktopSurfaces sync.Map // desktop shell HWND -> *privateDesktop

// Every hosted app runs on a private desktop. A job owns its entire process
// tree, including launchers and secondary windows.
type privateDesktop struct {
	parent    *privateDesktop
	session   bool
	shell     uintptr
	name      string
	handle    uintptr
	job       windows.Handle
	isolation *privateWorkspace
	trace     *appStartupTrace
	stack     desktopStack
	accessMu  sync.Mutex // protects process creation against resource disposal
	closed    bool
	once      sync.Once
}

func (d *privateDesktop) close() {
	if d == nil {
		return
	}
	d.once.Do(func() {
		d.accessMu.Lock()
		defer d.accessMu.Unlock()
		d.closed = true
		workerDesktops.Range(func(key, value any) bool {
			if value == d {
				workerDesktops.Delete(key)
				desktopSurfaces.Delete(key)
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
		if d.trace != nil {
			_ = d.trace.reader.Close()
		}
		d.isolation.close()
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
	return startHostedAppWithPackage(context.Background(), path, args, mode, "")
}

func startHostedAppWithPackage(ctx context.Context, path string, args []string, mode, packageDir string) (*exec.Cmd, *privateDesktop, int, error) {
	return startHostedAppInDesktop(ctx, path, args, mode, packageDir, nil, false)
}

func startHostedAppInDesktop(ctx context.Context, path string, args []string, mode, packageDir string, parent *privateDesktop, session bool) (*exec.Cmd, *privateDesktop, int, error) {
	return startHostedAppWithStorage(ctx, path, args, mode, packageDir, parent, session, "")
}

func startHostedAppWithStorage(ctx context.Context, path string, args []string, mode, packageDir string, parent *privateDesktop, session bool, storage string) (*exec.Cmd, *privateDesktop, int, error) {
	if mode == "" {
		mode = "isolated"
	}
	if mode != "isolated" {
		return nil, nil, 0, fmt.Errorf("App Lab supports isolated launches only")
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
	d.parent, d.session = parent, session
	if parent != nil {
		parent.accessMu.Lock()
		defer parent.accessMu.Unlock()
		if parent.closed {
			return nil, nil, 0, fmt.Errorf("desktop session is closed")
		}
		d.name = parent.name
	}
	original := resolved
	d.isolation, err = createPrivateWorkspaceAt(storage)
	if err == nil && parent != nil {
		d.isolation.shared = desktopDataDir(parent)
	}
	if err == nil {
		// Every app gets its own mutable installation copy. Regular Windows
		// permissions must not let one app update another app's cached binary.
		resolved, err = d.isolation.executable(ctx, resolved, packageDir)
	}
	if err == nil && isChromiumApp(original) {
		err = d.isolation.prepareDiscordRuntime(resolved)
	}
	if err == nil {
		args, err = d.isolation.launchArgs(original, args)
	}
	// Use the caller's normal desktop security for regular Windows processes.
	if err != nil {
		d.close()
		return nil, nil, 0, err
	}
	name, _ := windows.UTF16PtrFromString(d.name)
	if parent == nil {
		d.handle, _, err = procCreateDesktop.Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, 0x01ff, 0)
	} else {
		d.handle, _, err = modUser32.NewProc("OpenDesktopW").Call(uintptr(unsafe.Pointer(name)), 0, 0, 0x01ff)
	}
	if d.handle == 0 {
		d.close()
		return nil, nil, 0, fmt.Errorf("create private desktop: %w", err)
	}
	var jobName *uint16
	if session {
		jobName, _ = windows.UTF16PtrFromString(d.name)
	}
	d.job, err = windows.CreateJobObject(nil, jobName)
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
	// Job UI limits prevent Chromium from nesting its renderer sandbox jobs.
	// Keep its sandbox and owning job; expose the shared clipboard accurately
	// in isolation metadata. Native apps retain the clipboard restrictions.
	if !d.isolation.chromium && !session && parent == nil {
		clipboardLimits := uint32(0x00000002 | 0x00000004)
		if _, err = windows.SetInformationJobObject(d.job, windows.JobObjectBasicUIRestrictions, uintptr(unsafe.Pointer(&clipboardLimits)), uint32(unsafe.Sizeof(clipboardLimits))); err != nil {
			d.close()
			return nil, nil, 0, fmt.Errorf("protect desktop clipboard: %w", err)
		}
	}
	var output *os.File
	var input windows.Handle
	d.trace, output, input, err = newAppStartupTrace(session)
	if err != nil {
		d.close()
		return nil, nil, 0, fmt.Errorf("capture app startup: %w", err)
	}
	jobs := []windows.Handle{d.job}
	if session {
		args = append(args, d.name)
	}
	if parent != nil {
		jobs = []windows.Handle{parent.job, d.job}
	}
	process, err := d.isolation.startProcess(resolved, args, "WinSta0\\"+d.name, jobs, windows.Handle(output.Fd()), input)
	_ = output.Close()
	_ = windows.CloseHandle(input)
	if err != nil {
		d.close()
		return nil, nil, 0, err
	}
	windows.CloseHandle(process.Thread)
	d.trace.watch(process.Process)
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
	if desktop, ok := workerDesktops.Load(hwnd); ok {
		return desktop.(*privateDesktop).name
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
		workerDesktops.Store(hwnd, d)
	}
}
