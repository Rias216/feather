package apphost

import "fmt"

// DesktopWindow is an owned top-level window in a persistent desktop session.
// Bounds include the title bar and use the desktop's native pixels.
type DesktopWindow struct {
	Handle    uintptr `json:"handle"`
	App       string  `json:"app,omitempty"`
	Title     string  `json:"title"`
	X         int     `json:"x"`
	Y         int     `json:"y"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	Minimized bool    `json:"minimized"`
}

func (m *Manager) doDesktopWindow(o *owner, req Request) (any, error) {
	inst, _ := m.instanceFor(o, req.App)
	if inst == nil || inst.Kind != "desktop" || inst.retired.Load() {
		return nil, fmt.Errorf("select an owned desktop instance")
	}
	inst.targetMu.RLock()
	defer inst.targetMu.RUnlock()
	if inst.retired.Load() {
		return nil, fmt.Errorf("desktop is closed")
	}
	if req.Window != 0 && req.Window != uintptr(inst.targetHWND) {
		return nil, fmt.Errorf("desktop window changed; inspect before sending input")
	}
	if req.Action == "desktop-theme" {
		return nil, desktopSetTheme(inst.HWND, req.Colors)
	}
	if req.Action == "window" {
		if err := desktopWindowAction(inst.desktop, req); err != nil {
			return nil, err
		}
		o.mu.Lock()
		o.publishSnapshot()
		o.mu.Unlock()
		if m.OnChange != nil {
			m.OnChange(o.id, "window")
		}
	}
	return map[string]any{"app": inst.ID, "windows": desktopWindowInventory(o, inst)}, nil
}

// The caller holds the target's window read lock. Snapshot already owns it,
// so it must not acquire another RLock while disposal may be waiting to write.
func desktopWindowInventory(o *owner, inst *instanceInternal) []DesktopWindow {
	windows := inst.desktop.windows()
	o.mu.Lock()
	for i := range windows {
		for _, child := range o.instances {
			if child.DesktopID == inst.ID && windowPID(nativeHandle(windows[i].Handle)) == child.PID {
				windows[i].App = child.ID
			}
		}
	}
	o.mu.Unlock()
	return windows
}
