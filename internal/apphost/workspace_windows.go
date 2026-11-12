//go:build windows

package apphost

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

const desktopTaskbarHeight = 48

func desktopSetTheme(hwnd uintptr, colors []string) error {
	if len(colors) != 5 {
		return fmt.Errorf("desktop theme requires five hex colors")
	}
	values := make([]uintptr, 5)
	for i, color := range colors {
		if len(color) != 7 || color[0] != '#' {
			return fmt.Errorf("invalid desktop theme color")
		}
		data, err := hex.DecodeString(color[1:])
		if err != nil {
			return err
		}
		values[i] = uintptr(data[0])<<16 | uintptr(data[1])<<8 | uintptr(data[2])
	}
	for i, value := range values {
		name, _ := windows.UTF16PtrFromString("Feather.Color" + strconv.Itoa(i))
		if ok, _, err := modUser32.NewProc("SetPropW").Call(hwnd, uintptr(unsafe.Pointer(name)), value+1); ok == 0 {
			return err
		}
	}
	procPostMessageW.Call(hwnd, 0x8013, 0, 0)
	return nil
}

func windowClientSize(hwnd nativeHandle) (int, int) {
	var bounds rect
	procGetClientRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&bounds)))
	return int(bounds.Right - bounds.Left), int(bounds.Bottom - bounds.Top)
}

// A smaller preview resolution must not leave title bars outside the desktop.
// Minimized apps are fitted by the shell after restore, without restoring them.
func constrainDesktopWindows(d *privateDesktop, width, height int) error {
	fit := func(bounds rect) rect {
		w, h := min(bounds.Right-bounds.Left, int32(width)), min(bounds.Bottom-bounds.Top, int32(height-desktopTaskbarHeight))
		x, y := min(max(0, bounds.Left), int32(width)-w), min(max(0, bounds.Top), int32(height-desktopTaskbarHeight)-h)
		return rect{Left: x, Top: y, Right: x + w, Bottom: y + h}
	}
	for _, window := range d.windows() {
		if window.Minimized {
			// WinForms can replace native restore bounds with its own cached
			// geometry. Let the shell fit the window after the app restores it.
			name, _ := windows.UTF16PtrFromString("Feather.FitOnRestore")
			if ok, _, err := modUser32.NewProc("SetPropW").Call(window.Handle, uintptr(unsafe.Pointer(name)), 1); ok == 0 {
				return fmt.Errorf("schedule minimized desktop window fit: %w", err)
			}
			continue
		}
		original := rect{Left: int32(window.X), Top: int32(window.Y), Right: int32(window.X + window.Width), Bottom: int32(window.Y + window.Height)}
		bounds := fit(original)
		if zoomed, _, _ := modUser32.NewProc("IsZoomed").Call(window.Handle); zoomed != 0 {
			bounds = rect{Right: int32(width), Bottom: int32(height - desktopTaskbarHeight)}
		}
		if bounds != original {
			if ok, _, err := procSetWindowPos.Call(window.Handle, 0, uintptr(bounds.Left), uintptr(bounds.Top), uintptr(bounds.Right-bounds.Left), uintptr(bounds.Bottom-bounds.Top), 0x0014); ok == 0 {
				return fmt.Errorf("fit desktop window: %w", err)
			}
		}
	}
	return nil
}

func desktopShellLaunch(ctx context.Context, width, height int) (string, []string, error) {
	path, err := nativeHostExecutable(ctx)
	return path, []string{"--shell", strconv.Itoa(width), strconv.Itoa(height)}, err
}

func registerDesktopSurface(hwnd uintptr, d *privateDesktop) {
	d.shell = hwnd
	desktopSurfaces.Store(hwnd, d)
}

func setDesktopActive(shell, window uintptr) {
	name, _ := windows.UTF16PtrFromString("Feather.ActiveWindow")
	modUser32.NewProc("SetPropW").Call(shell, uintptr(unsafe.Pointer(name)), window)
	procPostMessageW.Call(shell, 0x8012, 0, 0) // repaint the active task without waiting for inventory
}

func desktopCancelClose(hwnd uintptr) { procPostMessageW.Call(hwnd, 0x8011, 0, 0) }

func (d *privateDesktop) ownsWindow(hwnd uintptr) bool {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(windowPID(nativeHandle(hwnd))))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	var member int32
	ok, _, _ := procIsProcessInJob.Call(uintptr(process), uintptr(d.job), uintptr(unsafe.Pointer(&member)))
	return ok != 0 && member != 0
}

// Enumerate owned windows, then apply the desktop's activation order.
func (d *privateDesktop) windows() []DesktopWindow {
	list := []DesktopWindow{}
	windowEnumeration.Lock()
	windowEnumeration.next++
	key := windowEnumeration.next
	windowEnumeration.visitors[key] = func(hwnd uintptr) uintptr {
		visible, _, _ := procIsWindowVisible.Call(hwnd)
		if visible == 0 || !d.ownsWindow(hwnd) {
			return 1
		}
		if _, shell := desktopSurfaces.Load(hwnd); shell {
			return 1
		}
		var bounds rect
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 || bounds.Right <= bounds.Left || bounds.Bottom <= bounds.Top {
			return 1
		}
		minimized, _, _ := modUser32.NewProc("IsIconic").Call(hwnd)
		list = append(list, DesktopWindow{Handle: hwnd, Title: windowTitle(nativeHandle(hwnd)), X: int(bounds.Left), Y: int(bounds.Top), Width: int(bounds.Right - bounds.Left), Height: int(bounds.Bottom - bounds.Top), Minimized: minimized != 0})
		return 1
	}
	windowEnumeration.Unlock()
	defer func() { windowEnumeration.Lock(); delete(windowEnumeration.visitors, key); windowEnumeration.Unlock() }()
	procEnumDesktopWindows.Call(d.handle, windowEnumerationCallback, key)
	return d.stackWindows(list)
}

func desktopPayload(hwnd uintptr, payload map[string]any) {
	if value, ok := desktopSurfaces.Load(hwnd); ok {
		payload["desktopWindows"] = value.(*privateDesktop).windows()
	}
}

func desktopWindowAction(d *privateDesktop, req Request) error {
	owned := false
	for _, window := range d.windows() {
		if window.Handle == req.Handle {
			owned = true
			break
		}
	}
	if !owned {
		return fmt.Errorf("window is not owned by this desktop")
	}
	if _, shell := desktopSurfaces.Load(req.Handle); shell {
		return fmt.Errorf("use desktop close/resize for the desktop itself")
	}
	switch req.Property {
	case "close":
		postWindowClose(nativeHandle(req.Handle))
	case "minimize":
		return desktopShellWindowCommand(d.shell, req.Handle, 2)
	case "restore":
		return desktopShellWindowCommand(d.shell, req.Handle, 1)
	case "maximize":
		return desktopShellWindowCommand(d.shell, req.Handle, 3)
	case "snap-left":
		return desktopShellWindowCommand(d.shell, req.Handle, 4)
	case "snap-right":
		return desktopShellWindowCommand(d.shell, req.Handle, 5)
	case "", "activate":
		return desktopShellWindowCommand(d.shell, req.Handle, 9)
	case "move":
		if req.Width < 100 || req.Height < 100 || req.Width > 4096 || req.Height > 4096 || req.X < 0 || req.Y < 0 {
			return fmt.Errorf("window move requires nonnegative x/y and width/height between 100 and 4096")
		}
		if ok, _, err := procSetWindowPos.Call(req.Handle, 0, uintptr(req.X), uintptr(req.Y), uintptr(req.Width), uintptr(req.Height), 0x0010); ok == 0 {
			return fmt.Errorf("move desktop window: %w", err)
		}
		modUser32.NewProc("RedrawWindow").Call(req.Handle, 0, 0, 0x0081) // invalidate window and all children
	default:
		return fmt.Errorf("window property must be activate, restore, minimize, maximize, snap-left, snap-right, move or close")
	}
	return nil
}

func desktopFocusedWindow(hwnd uintptr, method string, res map[string]any) {
	if method != "focus" {
		return
	}
	if value, ok := desktopSurfaces.Load(hwnd); ok {
		d := value.(*privateDesktop)
		if handle := uintptr(num(res["window"])); handle != 0 && d.ownsWindow(handle) {
			_ = desktopShellWindowCommand(hwnd, handle, 9)
		}
	}
}

func desktopControlHandle(root, handle uintptr) bool {
	if value, ok := desktopSurfaces.Load(root); ok {
		for _, window := range value.(*privateDesktop).windows() {
			child, _, _ := procIsChild.Call(window.Handle, handle)
			if handle == window.Handle || child != 0 {
				return true
			}
		}
	}
	return false
}

func desktopKeyboardWindow(hwnd uintptr) uintptr {
	value, ok := desktopSurfaces.Load(hwnd)
	if !ok {
		return hwnd
	}
	d := value.(*privateDesktop)
	name, _ := windows.UTF16PtrFromString("Feather.ActiveWindow")
	active, _, _ := modUser32.NewProc("GetPropW").Call(hwnd, uintptr(unsafe.Pointer(name)))
	if active == hwnd {
		return hwnd
	}
	for _, window := range d.windows() {
		if window.Handle == active && !window.Minimized {
			return uintptr(activeWindow(nativeHandle(active)))
		}
	}
	for _, window := range d.windows() {
		if !window.Minimized {
			return uintptr(activeWindow(nativeHandle(window.Handle)))
		}
	}
	return hwnd
}

func desktopPointTarget(hwnd uintptr, x, y float64) (uintptr, float64, float64) {
	value, ok := desktopSurfaces.Load(hwnd)
	if !ok {
		return hwnd, x, y
	}
	var desktopBounds rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&desktopBounds)))
	if y >= float64(desktopBounds.Bottom-desktopTaskbarHeight) {
		return hwnd, x, y
	}
	d := value.(*privateDesktop)
	for _, window := range d.windows() {
		if window.Minimized || x < float64(window.X) || y < float64(window.Y) || x >= float64(window.X+window.Width) || y >= float64(window.Y+window.Height) {
			continue
		}
		pt := point{X: int32(x), Y: int32(y)}
		procMapWindowPoints.Call(hwnd, window.Handle, uintptr(unsafe.Pointer(&pt)), 1)
		return window.Handle, float64(pt.X), float64(pt.Y)
	}
	return hwnd, x, y
}

func desktopActivatePoint(hwnd uintptr, x, y float64) {
	if _, ok := desktopSurfaces.Load(hwnd); !ok {
		// A click in an individual app preview also selects that window in
		// its containing desktop, without changing the agent's target app.
		if value, registered := workerDesktops.Load(hwnd); registered {
			if desktop := value.(*privateDesktop); desktop.parent != nil {
				_ = desktopShellWindowCommand(desktop.parent.shell, hwnd, 9)
			}
		}
		return
	}
	var bounds rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds)))
	if y >= float64(bounds.Bottom-desktopTaskbarHeight) {
		return
	} // taskbar selects its own app
	window, _, _ := desktopPointTarget(hwnd, x, y)
	// Host threads belong to the user's input desktop. Dispatch the raise
	// to the shell on the target desktop so selection also changes Z-order.
	_ = desktopShellWindowCommand(hwnd, window, 9)
}

func desktopCursor(root uintptr, cursor *AppPointer) *AppPointer {
	copy := *cursor
	pt := point{X: int32(cursor.X), Y: int32(cursor.Y)}
	procMapWindowPoints.Call(cursor.Surface, root, uintptr(unsafe.Pointer(&pt)), 1)
	copy.X, copy.Y, copy.Surface = float64(pt.X), float64(pt.Y), root
	return &copy
}

func fitDesktopApp(shell, hwnd uintptr, index int) {
	var bounds, appBounds rect
	procGetClientRect.Call(shell, uintptr(unsafe.Pointer(&bounds)))
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&appBounds)))
	workHeight := int(bounds.Bottom) - desktopTaskbarHeight
	width := min(int(appBounds.Right-appBounds.Left), min(int(bounds.Right)-80, 1060))
	height := min(int(appBounds.Bottom-appBounds.Top), workHeight-80)
	x := min(max(32, (int(bounds.Right)-width)/2-24)+index%4*24, int(bounds.Right)-width-24)
	y := min(max(32, (workHeight-height)/2-16)+index%4*24, workHeight-height-24)
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0x0010)
}
