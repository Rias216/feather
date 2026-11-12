//go:build windows

package apphost

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"math"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type nativeHandle uintptr

// NewCallback allocates a process-lifetime trampoline and cannot be released.
// Reuse one trampoline; per-enumeration visitors live only until Enum* returns.
var windowEnumeration = struct {
	sync.Mutex
	next     uintptr
	visitors map[uintptr]func(uintptr) uintptr
}{visitors: make(map[uintptr]func(uintptr) uintptr)}

var windowEnumerationCallback = syscall.NewCallback(func(hwnd, key uintptr) uintptr {
	windowEnumeration.Lock()
	visit := windowEnumeration.visitors[key]
	windowEnumeration.Unlock()
	if visit == nil {
		return 0
	}
	return visit(hwnd)
})

func enumerateWindows(parent uintptr, visit func(uintptr) uintptr) {
	windowEnumeration.Lock()
	windowEnumeration.next++
	key := windowEnumeration.next
	windowEnumeration.visitors[key] = visit
	windowEnumeration.Unlock()
	defer func() {
		windowEnumeration.Lock()
		delete(windowEnumeration.visitors, key)
		windowEnumeration.Unlock()
	}()
	if parent == 0 {
		procEnumWindows.Call(windowEnumerationCallback, key)
	} else {
		procEnumChildWindows.Call(parent, windowEnumerationCallback, key)
	}
}

func enumerateThreadWindows(thread uintptr, visit func(uintptr) uintptr) {
	windowEnumeration.Lock()
	windowEnumeration.next++
	key := windowEnumeration.next
	windowEnumeration.visitors[key] = visit
	windowEnumeration.Unlock()
	defer func() { windowEnumeration.Lock(); delete(windowEnumeration.visitors, key); windowEnumeration.Unlock() }()
	modUser32.NewProc("EnumThreadWindows").Call(thread, windowEnumerationCallback, key)
}

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procEnumWindows              = modUser32.NewProc("EnumWindows")
	procEnumChildWindows         = modUser32.NewProc("EnumChildWindows")
	procGetWindowTextW           = modUser32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = modUser32.NewProc("GetWindowTextLengthW")
	procGetClassNameW            = modUser32.NewProc("GetClassNameW")
	procIsWindowVisible          = modUser32.NewProc("IsWindowVisible")
	procGetWindowThreadProcessId = modUser32.NewProc("GetWindowThreadProcessId")
	procGetWindowRect            = modUser32.NewProc("GetWindowRect")
	procGetClientRect            = modUser32.NewProc("GetClientRect")
	procGetParent                = modUser32.NewProc("GetParent")
	procSetParent                = modUser32.NewProc("SetParent")
	procSetWindowPos             = modUser32.NewProc("SetWindowPos")
	procShowWindow               = modUser32.NewProc("ShowWindow")
	procGetWindowLongW           = modUser32.NewProc("GetWindowLongW")
	procSetWindowLongW           = modUser32.NewProc("SetWindowLongW")
	procGetDC                    = modUser32.NewProc("GetDC")
	procReleaseDC                = modUser32.NewProc("ReleaseDC")
	procPrintWindow              = modUser32.NewProc("PrintWindow")
	procPostMessageW             = modUser32.NewProc("PostMessageW")
	procSendMessageW             = modUser32.NewProc("SendMessageW")
	procSendMessageTimeoutW      = modUser32.NewProc("SendMessageTimeoutW")
	procIsChild                  = modUser32.NewProc("IsChild")
	procIsWindow                 = modUser32.NewProc("IsWindow")
	procDestroyWindow            = modUser32.NewProc("DestroyWindow")
	procRealChildWindowFromPoint = modUser32.NewProc("RealChildWindowFromPoint")
	procChildWindowFromPointEx   = modUser32.NewProc("ChildWindowFromPointEx")
	procMapWindowPoints          = modUser32.NewProc("MapWindowPoints")
	procGetWindow                = modUser32.NewProc("GetWindow")
	procIsWindowEnabled          = modUser32.NewProc("IsWindowEnabled")
	procGetMenuItemCount         = modUser32.NewProc("GetMenuItemCount")
	procGetMenuStringW           = modUser32.NewProc("GetMenuStringW")
	procGetSubMenu               = modUser32.NewProc("GetSubMenu")
	procGetMenuItemID            = modUser32.NewProc("GetMenuItemID")
	procGetMenuState             = modUser32.NewProc("GetMenuState")
	procMapVirtualKeyW           = modUser32.NewProc("MapVirtualKeyW")
	procGetMenu                  = modUser32.NewProc("GetMenu")
	procMenuItemFromPoint        = modUser32.NewProc("MenuItemFromPoint")
	procGetGUIThreadInfo         = modUser32.NewProc("GetGUIThreadInfo")

	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")
	procDeleteObject           = modGdi32.NewProc("DeleteObject")
	procGetDIBits              = modGdi32.NewProc("GetDIBits")
	procBitBlt                 = modGdi32.NewProc("BitBlt")

	procGetExitCodeProcess = modKernel32.NewProc("GetExitCodeProcess")

	modDwmapi                 = syscall.NewLazyDLL("dwmapi.dll")
	procDwmSetWindowAttribute = modDwmapi.NewProc("DwmSetWindowAttribute")

	modOle32             = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx   = modOle32.NewProc("CoInitializeEx")
	procCoCreateInstance = modOle32.NewProc("CoCreateInstance")
)

var (
	clsidTaskbarList = windows.GUID{Data1: 0x56fdf344, Data2: 0xfd6d, Data3: 0x11d0, Data4: [8]byte{0x95, 0x8a, 0x00, 0x60, 0x97, 0xc9, 0xa0, 0x90}}
	iidITaskbarList  = windows.GUID{Data1: 0x56fdf342, Data2: 0xfd6d, Data3: 0x11d0, Data4: [8]byte{0x95, 0x8a, 0x00, 0x60, 0x97, 0xc9, 0xa0, 0x90}}
)

const (
	gwlStyle                       = 0xFFFFFFF0 // -16
	gwlExStyle                     = 0xFFFFFFEC // -20
	wsPopup                        = 0x80000000
	wsChild                        = 0x40000000
	wsVisible                      = 0x10000000
	wsCaption                      = 0x00C00000
	wsThickFrame                   = 0x00040000
	wsSysMenu                      = 0x00080000
	wsMinimizeBox                  = 0x00020000
	wsMaximizeBox                  = 0x00010000
	wsExToolWindow                 = 0x00000080
	wsExAppWindow                  = 0x00040000
	swpNoZOrder                    = 0x0004
	swpNoActivate                  = 0x0010
	swpFrameChanged                = 0x0020
	swpShowWindow                  = 0x0040
	swHide                         = 0
	swShow                         = 5
	wmClose                        = 0x0010
	wmSetFocus                     = 0x0007
	processQueryLimitedInformation = 0x1000
	biRGB                          = 0
	dibRGBColors                   = 0
	wmMouseMove                    = 0x0200
	wmLButtonDown                  = 0x0201
	wmLButtonUp                    = 0x0202
	wmLButtonDblClk                = 0x0203
	wmRButtonDown                  = 0x0204
	wmRButtonUp                    = 0x0205
	wmMButtonDown                  = 0x0207
	wmMButtonUp                    = 0x0208
	wmMouseWheel                   = 0x020A
	wmMouseHWheel                  = 0x020E
	wmSetText                      = 0x000C
	mkLButton                      = 0x0001
	wheelDelta                     = 120
	smtoAbortIfHung                = 0x0002
	wmKeyDown                      = 0x0100
	wmKeyUp                        = 0x0101
	wmChar                         = 0x0102
	bmClick                        = 0x00F5
	pwRenderFullContent            = 0x00000002
	srccopy                        = 0x00CC0020
)

type rect struct {
	Left, Top, Right, Bottom int32
}

type point struct {
	X, Y int32
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

func findWindow(pid int, title string) (nativeHandle, string, error) {
	return findWindowExcept(pid, title, nil)
}

func findWindowExcept(pid int, title string, exclude map[nativeHandle]bool) (nativeHandle, string, error) {
	var bestHwnd uintptr
	var bestTitle string
	cleanTitle := strings.TrimSuffix(strings.ToLower(title), ".exe")

	enumerateWindows(0, func(hwnd uintptr) uintptr {
		if exclude[nativeHandle(hwnd)] {
			return 1
		}
		ret, _, _ := procIsWindowVisible.Call(hwnd)
		if ret == 0 {
			return 1 // continue enumeration
		}

		// Filter out tiny invisible overlay / tooltip windows
		var r rect
		procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		if (r.Right-r.Left) < 50 || (r.Bottom-r.Top) < 50 {
			return 1
		}

		var winPID uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))

		lenRet, _, _ := procGetWindowTextLengthW.Call(hwnd)
		textLen := int(lenRet)
		buf := make([]uint16, textLen+1)
		procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(textLen+1))
		winTitle := syscall.UTF16ToString(buf)
		winTitleLower := strings.ToLower(winTitle)

		if pid > 0 && int(winPID) == pid {
			if cleanTitle == "" || strings.Contains(winTitleLower, cleanTitle) || title == fmt.Sprint(pid) {
				bestHwnd = hwnd
				bestTitle = winTitle
				return 0 // stop enumeration
			}
		}

		if pid == 0 && cleanTitle != "" && strings.Contains(winTitleLower, cleanTitle) {
			bestHwnd = hwnd
			bestTitle = winTitle
			return 0 // stop enumeration
		}

		return 1
	})

	if bestHwnd == 0 {
		if pid > 0 {
			return 0, "", fmt.Errorf("no top-level window found for PID %d", pid)
		}
		return 0, "", fmt.Errorf("no window matching title %q found", title)
	}
	return nativeHandle(bestHwnd), bestTitle, nil
}

func windowPID(h nativeHandle) int {
	var pid uint32
	procGetWindowThreadProcessId.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
	return int(pid)
}

func windowTitle(h nativeHandle) string {
	var text [1024]uint16
	procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)))
	return windows.UTF16ToString(text[:])
}

func windowHandles() map[nativeHandle]bool {
	out := map[nativeHandle]bool{}
	enumerateWindows(0, func(h uintptr) uintptr { out[nativeHandle(h)] = true; return 1 })
	return out
}

// Follow only the launched process and its children. Single-instance apps can
// hand off to a pre-existing desktop process, which may create a fresh window.
// A new HWND or matching executable name does not make that process ours.
func findLaunchedWindow(pid int, before map[nativeHandle]bool) (nativeHandle, string, error) {
	if h, t, err := findWindowExcept(pid, "", before); err == nil {
		return h, t, nil
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, "", err
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	type process struct {
		id, parent int
	}
	var processes []process
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		processes = append(processes, process{int(entry.ProcessID), int(entry.ParentProcessID)})
	}
	family := map[int]bool{pid: true}
	for changed := true; changed; {
		changed = false
		for _, p := range processes {
			if family[p.parent] && !family[p.id] {
				family[p.id] = true
				changed = true
			}
		}
	}
	var candidate nativeHandle
	var title string
	for _, p := range processes {
		if !family[p.id] {
			continue
		}
		if h, t, e := findWindowExcept(p.id, "", before); e == nil {
			if candidate != 0 && candidate != h {
				return 0, "", fmt.Errorf("launcher created multiple candidate windows")
			}
			candidate, title = h, t
		}
	}
	if candidate == 0 {
		return 0, "", fmt.Errorf("application window has not appeared")
	}
	return candidate, title, nil
}

func validateControl(root nativeHandle, handle uintptr) error {
	valid, _, _ := procIsWindow.Call(handle)
	child, _, _ := procIsChild.Call(uintptr(root), handle)
	if valid == 0 || (handle != uintptr(root) && child == 0) {
		return fmt.Errorf("control handle is outside this app window")
	}
	return nil
}

type captureContext struct {
	mu      sync.Mutex
	handles map[uintptr]bool
	closed  bool
}

func newCaptureContext() *captureContext { return &captureContext{} }

// Workers belong to the app window and are released by the manager lifecycle.
func (c *captureContext) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for handle := range c.handles {
		releaseCapture(handle)
	}
	c.handles = nil
}

func (c *captureContext) capture(hwnd uintptr, quality int) (*FrameResult, error) {
	return c.captureOpts(hwnd, quality, 0)
}

// captureOpts grabs one window frame. quality selects the JPEG quality and
// maxWidth scales the frame down so the width never exceeds it (0 = native
// size). Oversized windows are rejected before allocating their bitmap.
func (c *captureContext) captureOpts(hwnd uintptr, quality, maxWidth int) (*FrameResult, error) {
	return c.captureFrame(hwnd, quality, maxWidth, "")
}

func (c *captureContext) captureFrame(hwnd uintptr, quality, maxWidth int, revision string) (*FrameResult, error) {
	return c.captureFrameDelta(hwnd, quality, maxWidth, revision, false)
}

func (c *captureContext) captureFrameDelta(hwnd uintptr, quality, maxWidth int, revision string, delta bool) (*FrameResult, error) {
	return c.captureFrameStreaming(hwnd, quality, maxWidth, revision, delta, false)
}

func (c *captureContext) captureFrameStreaming(hwnd uintptr, quality, maxWidth int, revision string, delta, streaming bool) (*FrameResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errors.New("app capture is closed")
	}
	if c.handles == nil {
		c.handles = map[uintptr]bool{}
	}
	c.handles[hwnd] = true
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res, err := uiaCall(ctx, "capture", map[string]any{"hwnd": hwnd, "quality": quality, "maxWidth": maxWidth, "revision": revision, "delta": delta, "streaming": streaming})
	if err != nil {
		return nil, err
	}
	return nativeFrameResult(res), nil
}

type windowState struct {
	parent, style, exStyle uintptr
	bounds                 rect
	pid                    int
}

var windowStates = struct {
	sync.Mutex
	saved map[nativeHandle]windowState
}{saved: map[nativeHandle]windowState{}}

func rememberWindow(h nativeHandle) {
	windowStates.Lock()
	defer windowStates.Unlock()
	if _, ok := windowStates.saved[h]; ok {
		return
	}
	hwnd := uintptr(h)
	state := windowState{pid: windowPID(h)}
	state.parent, _, _ = procGetParent.Call(hwnd)
	state.style, _, _ = procGetWindowLongW.Call(hwnd, uintptr(gwlStyle))
	state.exStyle, _, _ = procGetWindowLongW.Call(hwnd, uintptr(gwlExStyle))
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&state.bounds)))
	windowStates.saved[h] = state
}
func dockWindow(target, parent nativeHandle, x, y, w, h int) error {
	if w <= 0 || h <= 0 {
		return errors.New("dock requires positive width and height")
	}
	if target == 0 || parent == 0 {
		return errors.New("dock requires live app and Feather windows")
	}
	rememberWindow(target)
	hwnd := uintptr(target)
	origStyle, _, _ := procGetWindowLongW.Call(hwnd, uintptr(gwlStyle))
	procSetWindowLongW.Call(hwnd, uintptr(gwlStyle), (origStyle&^wsPopup&^wsCaption&^wsThickFrame)|wsChild|wsVisible)
	procSetParent.Call(hwnd, uintptr(parent))
	return syncWindowPos(target, x, y, w, h, true)
}
func undockWindow(target nativeHandle) error {
	windowStates.Lock()
	state, ok := windowStates.saved[target]
	delete(windowStates.saved, target)
	windowStates.Unlock()
	if !ok || target == 0 {
		return nil
	}
	hwnd := uintptr(target)
	if ret, _, _ := procIsWindow.Call(hwnd); ret == 0 {
		return nil
	}
	if windowPID(target) != state.pid {
		return nil
	}
	procSetParent.Call(hwnd, state.parent)
	procSetWindowLongW.Call(hwnd, uintptr(gwlStyle), state.style)
	procSetWindowLongW.Call(hwnd, uintptr(gwlExStyle), state.exStyle)
	r := state.bounds
	procSetWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpNoZOrder|swpNoActivate|swpFrameChanged)
	return nil
}
func syncWindowPos(target nativeHandle, x, y, w, h int, visible bool) error {
	if !visible {
		procShowWindow.Call(uintptr(target), swHide)
		return nil
	}
	ret, _, err := procSetWindowPos.Call(uintptr(target), 0, uintptr(int32(x)), uintptr(int32(y)), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate|swpShowWindow)
	if ret == 0 {
		return fmt.Errorf("position app window: %w", err)
	}
	return nil
}
func isolateWindow(h nativeHandle, parent nativeHandle) {
	if h == 0 {
		return
	}
	rememberWindow(h)
	hwnd := uintptr(h)
	exStyle, _, _ := procGetWindowLongW.Call(hwnd, uintptr(gwlExStyle))
	procSetWindowLongW.Call(hwnd, uintptr(gwlExStyle), (exStyle|wsExToolWindow)&^wsExAppWindow)
	// Keep menu and window styles intact: changing them breaks providers and
	// dialog routing. The preview captures the client area independently.
	// Preserve the application's size. Forcing a fixed-size utility into a
	// 1024x768 window leaves a tiny UI surrounded by a large blank preview.
	procSetWindowPos.Call(hwnd, 0, ^uintptr(31999), ^uintptr(31999), 0, 0, 0x0001 /* SWP_NOSIZE */ |swpNoZOrder|swpNoActivate|swpFrameChanged|swpShowWindow)
	removeFromTaskbar(hwnd)
}

func removeFromTaskbar(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	var exclude uint32 = 1
	procDwmSetWindowAttribute.Call(hwnd, 12 /* DWMWA_EXCLUDED_FROM_PEEK */, uintptr(unsafe.Pointer(&exclude)), 4)

	procCoInitializeEx.Call(0, 0x2 /* COINIT_APARTMENTTHREADED */)
	var punk unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidTaskbarList)),
		0,
		1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidITaskbarList)),
		uintptr(unsafe.Pointer(&punk)),
	)
	if hr == 0 && punk != nil {
		vtbl := *(**[8]uintptr)(punk)
		syscall.SyscallN(vtbl[3], uintptr(punk))       // HrInit
		syscall.SyscallN(vtbl[5], uintptr(punk), hwnd) // DeleteTab
		syscall.SyscallN(vtbl[2], uintptr(punk))       // Release
	}
}
func postWindowClose(h nativeHandle) {
	if h != 0 {
		procPostMessageW.Call(uintptr(h), wmClose, 0, 0)
	}
}

func isWindowAlive(h nativeHandle, pid int) bool {
	hwnd := uintptr(h)
	if hwnd != 0 {
		ret, _, _ := procIsWindow.Call(hwnd)
		if ret == 0 {
			return false
		}
		if pid > 0 && windowPID(h) != pid {
			return false
		}
	}
	if pid > 0 {
		hProc, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
		if err != nil {
			return false
		}
		defer syscall.CloseHandle(hProc)
		var exitCode uint32
		ret, _, _ := procGetExitCodeProcess.Call(uintptr(hProc), uintptr(unsafe.Pointer(&exitCode)))
		return ret != 0 && exitCode == 259 // STILL_ACTIVE
	}
	return hwnd != 0
}

func closeWindow(h nativeHandle, pid int) {
	// A recycled HWND must never close or terminate a different application.
	if h == 0 || windowPID(h) != pid {
		return
	}
	hwnd := uintptr(h)
	if hwnd != 0 {
		if pid <= 0 || windowPID(h) != pid {
			return
		}
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	if pid > 0 {
		if hProc, err := syscall.OpenProcess(0x00100001 /* SYNCHRONIZE | PROCESS_TERMINATE */, false, uint32(pid)); err == nil {
			event, _ := syscall.WaitForSingleObject(hProc, 2000)
			if event != 0 {
				syscall.TerminateProcess(hProc, 0)
			}
			syscall.CloseHandle(hProc)
		}
	}
}

func inspectElements(ctx context.Context, h nativeHandle, pid int) ([]UIElement, error) {
	return uiaInspect(ctx, uintptr(h), pid, 0)
}

// Pattern failures do not justify replay: a provider may have applied the
// action before reporting an error. Only a definite unsupported pattern can
// use a verified classic Win32 fallback.
func clickElement(ctx context.Context, h nativeHandle, pid int, elem UIElement) error {
	_, err := invokeElement(ctx, h, pid, elem)
	return err
}

func invokeElement(ctx context.Context, h nativeHandle, pid int, elem UIElement) (map[string]any, error) {
	res, err := uiaInvoke(ctx, uintptr(h), pid, elem)
	if unsupportedPattern(err) && elem.Handle != 0 && elem.Ref == "" {
		if err := validateControlHandle(h, elem.Handle); err != nil {
			return nil, err
		}
		if nativeControlClass(controlClass(elem.Handle)) != "button" {
			return nil, err
		}
		return map[string]any{"invoked": true}, clickHandle(elem.Handle)
	}
	return res, err
}
func typeElement(ctx context.Context, h nativeHandle, pid int, elem UIElement, text string) error {
	handle, err := uiaSetValue(ctx, uintptr(h), pid, elem, text)
	var native *nativeError
	if errors.As(err, &native) && native.Code == "verification_failed" && handle != 0 {
		// RichEdit's UIA provider adds a paragraph terminator; verify the same
		// completed write through its native text value, without sending it again.
		if validateControlHandle(h, handle) == nil && getTextByHandle(handle) == text {
			return nil
		}
	}
	if unsupportedPattern(err) && handle != 0 {
		if err := validateControlHandle(h, handle); err != nil {
			return err
		}
		class := nativeControlClass(controlClass(handle))
		if class != "edit" && !strings.HasPrefix(class, "richedit") {
			return err
		}
		style, _, _ := procGetWindowLongW.Call(handle, uintptr(gwlStyle))
		if style&0x0800 != 0 { // ES_READONLY also applies to multiline/RichEdit controls.
			return errors.New("control is read-only")
		}
		_, err = typeIntoHandle(handle, text)
	}
	return err
}

func controlClass(handle uintptr) string {
	var class [256]uint16
	procGetClassNameW.Call(handle, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	return syscall.UTF16ToString(class[:])
}

func validateControlHandle(root nativeHandle, handle uintptr) error {
	if handle == 0 || root == 0 {
		return errors.New("app window unavailable")
	}
	alive, _, _ := procIsWindow.Call(handle)
	child, _, _ := procIsChild.Call(uintptr(root), handle)
	belongs := handle == uintptr(root) || child != 0 || desktopControlHandle(uintptr(root), handle)
	// Owned modal dialogs are top-level windows rather than IsChild descendants.
	for ancestor, depth := handle, 0; !belongs && ancestor != 0 && depth < 32; depth++ {
		ancestor, _, _ = procGetParent.Call(ancestor)
		belongs = ancestor == uintptr(root)
	}
	if alive == 0 || !belongs {
		return errors.New("control handle is stale or outside this app window")
	}
	return nil
}
func keyboardTarget(hwnd uintptr) uintptr {
	if focus := focusedControl(hwnd); focus != 0 {
		return focus
	}
	return findInputTarget(hwnd)
}

// guiThreadInfo mirrors GUITHREADINFO for GetGUIThreadInfo.
type guiThreadInfo struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       rect
}

func focusedControl(hwnd uintptr) uintptr {
	tid, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	if tid == 0 {
		return 0
	}
	var info guiThreadInfo
	info.cbSize = uint32(unsafe.Sizeof(info))
	ret, _, _ := procGetGUIThreadInfo.Call(tid, uintptr(unsafe.Pointer(&info)))
	if ret == 0 {
		return 0
	}
	if err := validateControl(nativeHandle(hwnd), info.hwndFocus); err != nil {
		return 0
	}
	if validateControlHandle(nativeHandle(hwnd), info.hwndFocus) != nil {
		return 0
	}
	return info.hwndFocus
}

func findInputTarget(hwnd uintptr) uintptr {
	isInputClass := func(c uintptr) bool {
		var buf [256]uint16
		procGetClassNameW.Call(c, uintptr(unsafe.Pointer(&buf[0])), 256)
		cls := strings.ToLower(syscall.UTF16ToString(buf[:]))
		return strings.Contains(cls, "edit") ||
			strings.Contains(cls, "render") ||
			strings.Contains(cls, "input") ||
			strings.Contains(cls, "scintilla") ||
			strings.Contains(cls, "textfield")
	}

	current := hwnd
	for depth := 0; depth < 6; depth++ {
		var found, first uintptr
		enumerateWindows(current, func(child uintptr) uintptr {
			if isInputClass(child) {
				found = child
				return 0 // stop enumeration
			}
			if first == 0 {
				first = child
			}
			return 1
		})
		next := found
		if next == 0 {
			next = first
		}
		if next == 0 || next == current {
			break
		}
		current = next
		if found != 0 {
			break // interactive class: stop descending
		}
	}
	if current == 0 {
		return hwnd
	}
	return current
}

// sendTimeout delivers a message that must be processed but must never wedge
// the runner if the target application is hung.
func sendTimeout(hwnd uintptr, msg uintptr, wParam uintptr, lParam uintptr, timeoutMs uintptr) (uintptr, bool) {
	var result uintptr
	ret, _, _ := procSendMessageTimeoutW.Call(hwnd, msg, wParam, lParam, smtoAbortIfHung, timeoutMs, uintptr(unsafe.Pointer(&result)))
	return result, ret != 0
}

func typeDirect(h nativeHandle, text string) error {
	h = nativeHandle(desktopKeyboardWindow(uintptr(h)))
	chars, err := syscall.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("invalid app text: %w", err)
	}
	hwnd := uintptr(activeWindow(h))
	if hwnd == 0 {
		return errors.New("no window target")
	}
	target := keyboardTarget(hwnd)
	for _, ch := range chars[:len(chars)-1] {
		// PostMessage is non-blocking and works for queue-driven apps; fall
		// back to a timeout-guarded SendMessage for controls (Notepad's Edit)
		// that only handle synchronous delivery.
		if post, _, _ := procPostMessageW.Call(target, wmChar, uintptr(ch), 0); post == 0 {
			sendTimeout(target, wmChar, uintptr(ch), 0, 500)
		}
	}
	return nil
}

// Modifier messages do not alter another process's keyboard state. Resolve
// classic menu accelerators to their native command instead of faking hotkeys.
func nativeMenuShortcut(hwnd uintptr, combo string) error {
	menu, _, _ := procGetMenu.Call(hwnd)
	normalize := func(s string) string { return strings.ReplaceAll(strings.ToLower(s), " ", "") }
	var command uintptr
	var walk func(uintptr, int)
	walk = func(menu uintptr, depth int) {
		if menu == 0 || depth > 16 || command != 0 {
			return
		}
		count, _, _ := procGetMenuItemCount.Call(menu)
		if count > 512 {
			return
		}
		for i := uintptr(0); i < count; i++ {
			var label [512]uint16
			procGetMenuStringW.Call(menu, i, uintptr(unsafe.Pointer(&label[0])), 512, 0x400)
			parts := strings.Split(syscall.UTF16ToString(label[:]), "\t")
			state, _, _ := procGetMenuState.Call(menu, i, 0x400)
			if len(parts) > 1 && normalize(parts[len(parts)-1]) == normalize(combo) && state&3 == 0 {
				id, _, _ := procGetMenuItemID.Call(menu, i)
				if id != 0 && uint32(id) != 0xffffffff {
					command = id
					return
				}
			}
			sub, _, _ := procGetSubMenu.Call(menu, i)
			walk(sub, depth+1)
			if command != 0 {
				return
			}
		}
	}
	walk(menu, 0)
	if command == 0 {
		return fmt.Errorf("shortcut %q has no native menu command; invoke an exposed control or use the app's API", combo)
	}
	if ret, _, _ := procPostMessageW.Call(hwnd, 0x0111 /* WM_COMMAND */, command|1<<16, 0); ret == 0 {
		return errors.New("native menu command rejected")
	}
	return nil
}
func sendWindowKey(h nativeHandle, keyCombo string) error {
	hwnd := uintptr(activeWindow(nativeHandle(desktopKeyboardWindow(uintptr(h)))))
	target := keyboardTarget(hwnd)
	modifiers, key := parseKeyCombo(keyCombo)
	if key == 0 {
		return fmt.Errorf("unsupported key %q", keyCombo)
	}
	if len(modifiers) > 0 {
		return nativeMenuShortcut(hwnd, keyCombo)
	}
	scan, _, _ := procMapVirtualKeyW.Call(key, 0)
	down := uintptr(1) | (scan << 16)
	up := down | 1<<30 | 1<<31
	if ret, _, _ := procPostMessageW.Call(target, wmKeyDown, key, down); ret == 0 {
		return errors.New("key delivery rejected")
	}
	if ret, _, _ := procPostMessageW.Call(target, wmKeyUp, key, up); ret == 0 {
		return errors.New("key release rejected")
	}
	return nil
}

// A disabled main window can have an enabled owned modal dialog. Keep the app
// identity fixed, but inspect/capture/input the current surface of that app.
func activeWindow(root nativeHandle) nativeHandle {
	enabled, _, _ := procIsWindowEnabled.Call(uintptr(root))
	if enabled == 0 {
		if popup, _, _ := procGetWindow.Call(uintptr(root), 6 /* GW_ENABLEDPOPUP */); popup != 0 {
			return nativeHandle(popup)
		}
	}
	return root
}

// childAtPoint resolves the deepest child window under client point (x, y).
func childAtPoint(hwnd uintptr, x, y float64) (uintptr, point) {
	if target, localX, localY := desktopPointTarget(hwnd, x, y); target != hwnd {
		return childAtPoint(target, localX, localY)
	}
	pt := point{X: int32(x), Y: int32(y)}
	target := hwnd
	// WinForms menus are owned top-level windows, not child HWNDs. Route an
	// explicit client point through this app's own popup before descending;
	// otherwise a menu-item click can accidentally hit the canvas underneath.
	var screen = pt
	procMapWindowPoints.Call(hwnd, 0, uintptr(unsafe.Pointer(&screen)), 1)
	thread, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	var popup uintptr
	enumerateThreadWindows(thread, func(candidate uintptr) uintptr {
		if candidate == hwnd {
			return 1
		}
		visible, _, _ := procIsWindowVisible.Call(candidate)
		enabled, _, _ := procIsWindowEnabled.Call(candidate)
		if visible == 0 || enabled == 0 || strings.EqualFold(controlClass(candidate), "tooltips_class32") {
			return 1
		}
		owner, _, _ := procGetWindow.Call(candidate, 4) // GW_OWNER
		for depth := 0; owner != 0 && owner != hwnd && depth < 32; depth++ {
			owner, _, _ = procGetWindow.Call(owner, 4)
		}
		if owner != hwnd {
			return 1
		}
		var bounds rect
		if ok, _, _ := procGetWindowRect.Call(candidate, uintptr(unsafe.Pointer(&bounds))); ok != 0 && screen.X >= bounds.Left && screen.X < bounds.Right && screen.Y >= bounds.Top && screen.Y < bounds.Bottom {
			popup = candidate
			return 0
		}
		return 1
	})
	if popup != 0 {
		procMapWindowPoints.Call(hwnd, popup, uintptr(unsafe.Pointer(&pt)), 1)
		target = popup
	}
	for {
		packed := uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
		child, _, _ := procChildWindowFromPointEx.Call(target, packed, 0) // CWP_ALL
		if child == 0 || child == target {
			break
		}
		procMapWindowPoints.Call(target, child, uintptr(unsafe.Pointer(&pt)), 1)
		target = child
	}
	return target, pt
}

func sendWindowClick(h nativeHandle, x, y float64) error {
	return sendWindowMouse(h, x, y, "left", 1)
}

func sendWindowMouseMove(h nativeHandle, x, y float64) error {
	hwnd := uintptr(activeWindow(h))
	if hwnd == 0 {
		return errors.New("no window target")
	}
	if err := validateMousePoint(hwnd, x, y); err != nil {
		return err
	}
	target, pt := childAtPoint(hwnd, x, y)
	lParam := (uintptr(uint16(pt.Y)) << 16) | uintptr(uint16(pt.X))
	if ok, _, err := procPostMessageW.Call(target, wmMouseMove, 0, lParam); ok == 0 {
		return fmt.Errorf("mouse move rejected: %w", err)
	}
	return nil
}

func validateMousePoint(hwnd uintptr, x, y float64) error {
	var bounds rect
	if ok, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		return errors.New("app window unavailable")
	}
	if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) || x < 0 || y < 0 || x >= float64(bounds.Right) || y >= float64(bounds.Bottom) || x > 32767 || y > 32767 {
		return errors.New("mouse coordinates must be inside the app client area")
	}
	return nil
}

func sendWindowMouse(h nativeHandle, x, y float64, button string, clicks int) error {
	hwnd := uintptr(activeWindow(h))
	if hwnd == 0 {
		return errors.New("no window target")
	}
	if err := validateMousePoint(hwnd, x, y); err != nil {
		return err
	}
	desktopActivatePoint(hwnd, x, y)

	target, pt := childAtPoint(hwnd, x, y)
	lParam := (uintptr(uint16(pt.Y)) << 16) | uintptr(uint16(pt.X))

	var clsBuf [64]uint16
	procGetClassNameW.Call(target, uintptr(unsafe.Pointer(&clsBuf[0])), 64)
	clsName := syscall.UTF16ToString(clsBuf[:])

	if clicks >= 2 && strings.EqualFold(clsName, "Button") {
		// Classic Win32 buttons synthesize the second click from a double-click message.
		sendTimeout(target, wmSetFocus, 0, 0, 500)
		procPostMessageW.Call(target, wmLButtonDblClk, mkLButton, lParam)
		return nil
	}

	down, up, double, wp, err := pointerMessages(button)
	if err != nil {
		return err
	}

	if strings.EqualFold(clsName, "Button") && (button == "" || strings.EqualFold(button, "left")) {
		sendTimeout(target, wmSetFocus, 0, 0, 500)
		// BM_CLICK already synthesizes the button press/release. Posting both
		// mouse messages and BM_CLICK can invoke a control twice.
		procPostMessageW.Call(target, bmClick, 0, 0)
		return nil
	}

	sendTimeout(target, wmSetFocus, 0, 0, 500)
	procPostMessageW.Call(target, wmMouseMove, 0, lParam)
	for i := 0; i < max(1, clicks); i++ {
		message := down
		if i == 1 {
			message = double
		}
		procPostMessageW.Call(target, message, wp, lParam)
		procPostMessageW.Call(target, up, 0, lParam)
	}
	return nil
}

// sendWindowScroll posts wheel events at client point (x, y). delta is in
// wheel steps (positive = up/left, negative = down/right); one step is 120.
func sendWindowScroll(h nativeHandle, x, y float64, delta int, horizontal bool) error {
	hwnd := uintptr(activeWindow(h))
	if hwnd == 0 {
		return errors.New("no window target")
	}
	if delta == 0 {
		return nil
	}
	if err := validateMousePoint(hwnd, x, y); err != nil {
		return err
	}
	target, pt := childAtPoint(hwnd, x, y)
	msg := uintptr(wmMouseWheel)
	if horizontal {
		msg = wmMouseHWheel
	}
	// Wheel messages want screen coordinates, not client coordinates.
	screenPt := pt
	procMapWindowPoints.Call(target, 0, uintptr(unsafe.Pointer(&screenPt)), 1)
	lParam := (uintptr(uint16(screenPt.Y)) << 16) | uintptr(uint16(screenPt.X))
	steps := delta
	if steps < 0 {
		steps = -steps
	}
	for i := 0; i < steps; i++ {
		amount := int32(wheelDelta)
		if delta < 0 {
			amount = -amount
		}
		if horizontal {
			// Step deltas are positive for left, while WM_MOUSEHWHEEL uses
			// positive native wheel units for right.
			amount = -amount
		}
		procPostMessageW.Call(target, msg, uintptr(amount)<<16, lParam)
	}
	return nil
}

// setTextByHandle delivers WM_SETTEXT directly to a control HWND. It verifies
// the write with WM_GETTEXT, because some custom controls (Notepad's
// RichEditD2DPT among them) accept the message without applying it. Text is
// replaced by this message; callers verify with typeIntoHandle.
func setTextByHandle(hwnd uintptr, text string) error {
	if hwnd == 0 {
		return errors.New("no window target")
	}
	p, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return err
	}
	if _, ok := sendTimeout(hwnd, wmSetText, 0, uintptr(unsafe.Pointer(p)), 1000); !ok {
		return fmt.Errorf("WM_SETTEXT timed out (control %d hung or invalid)", hwnd)
	}
	return nil
}

// Replace text once and verify. A failed/uncertain write is never appended or replayed.
func typeIntoHandle(hwnd uintptr, text string) (string, error) {
	if err := setTextByHandle(hwnd, text); err != nil {
		return "", err
	}
	actual := getTextByHandle(hwnd)
	if actual != text {
		return actual, fmt.Errorf("control %d did not verify text replacement; input was not replayed", hwnd)
	}
	return actual, nil
}

// clickHandle posts a click sequence to an exact control HWND.
func clickHandle(hwnd uintptr) error {
	if hwnd == 0 {
		return errors.New("no window target")
	}
	var clsBuf [64]uint16
	procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&clsBuf[0])), 64)
	if strings.EqualFold(syscall.UTF16ToString(clsBuf[:]), "Button") {
		if _, ok := sendTimeout(hwnd, bmClick, 0, 0, 1000); !ok {
			return errors.New("button invocation failed or timed out; not replayed")
		}
		return nil
	}
	sendTimeout(hwnd, wmSetFocus, 0, 0, 500)
	procPostMessageW.Call(hwnd, wmLButtonDown, mkLButton, 0)
	procPostMessageW.Call(hwnd, wmLButtonUp, 0, 0)
	return nil
}

func quotePS(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// execHideWindow returns the SysProcAttr that hides a child console window.
func execHideWindow() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true}
}

const (
	wmGetText       = 0x000D
	wmGetTextLength = 0x000E
)

// getTextByHandle reads a control's text via WM_GETTEXT. It is the ground
// truth for classic controls whose UIA patterns are missing or stale.
func getTextByHandle(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	var length uintptr
	procSendMessageTimeoutW.Call(hwnd, wmGetTextLength, 0, 0, smtoAbortIfHung, 500, uintptr(unsafe.Pointer(&length)))
	if length == 0 || length > 1<<20 {
		return ""
	}
	buf := make([]uint16, length+1)
	var n uintptr
	procSendMessageTimeoutW.Call(hwnd, wmGetText, uintptr(length+1), uintptr(unsafe.Pointer(&buf[0])), smtoAbortIfHung, 1000, uintptr(unsafe.Pointer(&n)))
	if n > uintptr(len(buf)) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}
