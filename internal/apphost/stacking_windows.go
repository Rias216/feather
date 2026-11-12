//go:build windows

package apphost

import (
	"sort"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Private desktops never take the user's foreground input. Track their own
// activation order so foreground-lock restrictions on native Z-order cannot
// leave the clicked app covered in either the preview or pointer hit testing.
type desktopStack struct {
	sync.Mutex
	order  []uintptr // owner groups, front first
	active uintptr
}

func (d *privateDesktop) windowGroup(window uintptr) uintptr {
	for depth := 0; depth < 32; depth++ {
		parent, _, _ := procGetWindow.Call(window, 4) // GW_OWNER
		if parent == 0 || parent == d.shell || !d.ownsWindow(parent) {
			break
		}
		window = parent
	}
	return window
}

// Caller holds the stack lock. Raising an owner also raises its dialogs;
// their native order within the group keeps a modal above its parent.
func (s *desktopStack) raise(group uintptr) {
	for i, handle := range s.order {
		if handle == group {
			copy(s.order[1:i+1], s.order[:i])
			s.order[0] = group
			return
		}
	}
	s.order = append([]uintptr{group}, s.order...)
}

func (d *privateDesktop) raiseWindow(window uintptr) {
	if window == d.shell || !d.ownsWindow(window) {
		return
	}
	group := d.windowGroup(window)
	d.stack.Lock()
	d.stack.raise(group)
	d.stack.active = window
	d.stack.Unlock()
}

func (d *privateDesktop) stackWindows(list []DesktopWindow) []DesktopWindow {
	groups := make(map[uintptr]uintptr, len(list))
	live := make(map[uintptr]bool, len(list))
	for _, window := range list {
		group := d.windowGroup(window.Handle)
		groups[window.Handle] = group
		live[group] = true
	}
	name, _ := windows.UTF16PtrFromString("Feather.ActiveWindow")
	active, _, _ := modUser32.NewProc("GetPropW").Call(d.shell, uintptr(unsafe.Pointer(name)))
	d.stack.Lock()
	defer d.stack.Unlock()
	kept := d.stack.order[:0]
	known := make(map[uintptr]bool, len(live))
	for _, group := range d.stack.order {
		if live[group] {
			kept = append(kept, group)
			known[group] = true
		}
	}
	d.stack.order = kept
	// Newly opened windows start in front, retaining their initial native order.
	for i := len(list) - 1; i >= 0; i-- {
		group := groups[list[i].Handle]
		if !known[group] {
			d.stack.raise(group)
			known[group] = true
		}
	}
	// Taskbar, launcher and keyboard activation happen inside the shell.
	if active != d.stack.active {
		if group, ok := groups[active]; ok {
			d.stack.raise(group)
		}
		d.stack.active = active
	}
	positions := make(map[uintptr]int, len(d.stack.order))
	for i, group := range d.stack.order {
		positions[group] = i
	}
	sort.SliceStable(list, func(i, j int) bool {
		return positions[groups[list[i].Handle]] < positions[groups[list[j].Handle]]
	})
	return list
}
