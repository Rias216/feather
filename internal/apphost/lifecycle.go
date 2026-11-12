package apphost

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// A provider can hang; callers waiting behind it must still honor deadlines.
type contextMutex struct {
	once sync.Once
	gate chan struct{}
}

func (m *contextMutex) LockContext(ctx context.Context) error {
	m.once.Do(func() { m.gate = make(chan struct{}, 1) })
	select {
	case m.gate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			m.Unlock()
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (m *contextMutex) Lock()   { _ = m.LockContext(context.Background()) }
func (m *contextMutex) Unlock() { <-m.gate }

var claimedWindows = struct {
	sync.Mutex
	apps map[nativeHandle]*instanceInternal
}{apps: make(map[nativeHandle]*instanceInternal)}

func (inst *instanceInternal) canForceClose() bool {
	return inst.desktop != nil || (inst.cmd != nil && inst.cmd.Process != nil && inst.PID == inst.cmd.Process.Pid)
}

func claimWindow(inst *instanceInternal) error {
	claimedWindows.Lock()
	defer claimedWindows.Unlock()
	if previous := claimedWindows.apps[inst.targetHWND]; previous != nil && isWindowAlive(previous.targetHWND, previous.PID) {
		return fmt.Errorf("window is already controlled by owner %s as %s; detach it first", previous.Owner, previous.ID)
	}
	claimedWindows.apps[inst.targetHWND] = inst
	return nil
}

func releaseWindow(inst *instanceInternal) {
	claimedWindows.Lock()
	defer claimedWindows.Unlock()
	if claimedWindows.apps[inst.targetHWND] == inst {
		delete(claimedWindows.apps, inst.targetHWND)
	}
}

// Close apps before their containing desktop. Their current directories and
// in-flight file handles can otherwise prevent shared storage from being removed.
func disposeInstances(instances []*instanceInternal, explicitClose bool) {
	for _, inst := range instances {
		if inst.Kind != "desktop" {
			disposeInstance(inst, explicitClose)
		}
	}
	for _, inst := range instances {
		if inst.Kind == "desktop" {
			disposeInstance(inst, explicitClose)
		}
	}
}

// Called under the owner lock before releasing a desktop's resources.
func retireDesktopChildren(o *owner, desktopID string) []*instanceInternal {
	var children []*instanceInternal
	for id, inst := range o.instances {
		if inst.DesktopID == desktopID {
			inst.retired.Store(true)
			children = append(children, inst)
			delete(o.instances, id)
		}
	}
	return children
}

func disposeInstance(inst *instanceInternal, explicitClose bool) {
	inst.retired.Store(true)
	inst.targetMu.Lock()
	defer inst.targetMu.Unlock()
	inst.mu.Lock()
	defer inst.mu.Unlock()
	defer releaseWindow(inst)
	inst.pointer.cancel()
	if inst.desktop != nil && isWindowAlive(inst.targetHWND, inst.PID) {
		// Private launches have no exec.Cmd. Let the owned application handle
		// WM_CLOSE and flush its profile before closing its kill-on-close job.
		closeWindow(inst.targetHWND, inst.PID)
	}
	if inst.cmd != nil && inst.cmd.Process != nil {
		// A launcher can hand off a new window to an existing shared process.
		// Owning that window does not authorize killing the shared process.
		if isWindowAlive(inst.targetHWND, inst.PID) {
			if inst.PID == inst.cmd.Process.Pid {
				closeWindow(inst.targetHWND, inst.PID)
			} else {
				postWindowClose(inst.targetHWND)
			}
		}
		_ = inst.cmd.Process.Kill()
	} else {
		if explicitClose && isWindowAlive(inst.targetHWND, inst.PID) {
			postWindowClose(inst.targetHWND)
		}
	}
	_ = undockWindow(inst.targetHWND)
	releaseUIA(uintptr(inst.targetHWND))
	if inst.capCtx != nil {
		inst.capCtx.close()
	}
	inst.desktop.close()
	inst.saved.close()
}

// Detach relinquishes ownership without closing even a launched application.
func detachInstance(inst *instanceInternal) {
	inst.retired.Store(true)
	inst.targetMu.Lock()
	defer inst.targetMu.Unlock()
	inst.mu.Lock()
	defer inst.mu.Unlock()
	defer releaseWindow(inst)
	inst.pointer.cancel()
	_ = undockWindow(inst.targetHWND)
	releaseUIA(uintptr(inst.targetHWND))
	if inst.capCtx != nil {
		inst.capCtx.close()
	}
}

// Called under the owner lock. Private jobs can replace an updater/splash HWND
// without exiting. Follow only windows owned by that job, invalidate old refs,
// and tolerate a gap while the renderer starts. Never block active input.
func (m *Manager) keepInstanceWindow(inst *instanceInternal) bool {
	if !inst.targetMu.TryLock() {
		return true
	}
	defer inst.targetMu.Unlock()
	if inst.targetHWND == 0 || isWindowAlive(inst.targetHWND, inst.PID) {
		if inst.targetHWND != 0 && inst.Kind != "desktop" {
			inst.Title = windowTitle(inst.targetHWND)
		}
		inst.missingWindowSince = time.Time{}
		return true
	}
	// A desktop's shell is persistent, never an updater window. If it exits,
	// dispose the owned session rather than adopting one of its child apps.
	if inst.Kind == "desktop" {
		return false
	}
	if inst.desktop == nil && inst.cmd == nil {
		return false
	}
	var hwnd nativeHandle
	var title string
	var err error
	if inst.desktop != nil {
		hwnd, title, err = inst.desktop.findWindow()
	} else {
		// After launch, only follow the process family. A matching executable
		// name is insufficient: it could belong to another user's app instance.
		hwnd, title, err = findLaunchedWindow(inst.PID, inst.beforeWindows)
		if err != nil && inst.launchPID != inst.PID {
			hwnd, title, err = findLaunchedWindow(inst.launchPID, inst.beforeWindows)
		}
	}
	if err == nil {
		old, previous := inst.targetHWND, inst.Instance
		inst.pointer.cancel()
		_ = undockWindow(old)
		releaseWindow(inst)
		inst.targetHWND, inst.HWND, inst.PID, inst.Title = hwnd, uintptr(hwnd), windowPID(hwnd), title
		if err := claimWindow(inst); err != nil {
			inst.targetHWND = old
			inst.Instance = previous
			return false
		}
		releaseUIA(uintptr(old))
		if inst.capCtx != nil {
			inst.capCtx.close()
			inst.capCtx = newCaptureContext()
		}
		registerWorkerDesktop(uintptr(hwnd), inst.desktop)
		if inst.desktop != nil && inst.desktop.parent != nil {
			fitDesktopApp(inst.desktop.parent.shell, uintptr(hwnd), 0)
		}
		if inst.desktop == nil {
			isolateWindow(hwnd, m.parentHWND)
		}
		inst.Docked = false
		inst.Elements, inst.Marks, inst.Cursor = nil, 0, nil
		inst.Width, inst.Height = 0, 0
		inst.missingWindowSince = time.Time{}
		return true
	}
	if inst.desktop != nil && !inst.desktop.hasProcesses() {
		return false
	}
	// A live owned job can spend a long time updating without a visible window.
	// Window absence alone never authorizes killing its remaining processes.
	if inst.desktop != nil {
		return true
	}
	if inst.missingWindowSince.IsZero() {
		inst.missingWindowSince = time.Now()
	}
	return time.Since(inst.missingWindowSince) < 15*time.Second
}

// Launch waits outside the registry lock. Existing apps and the sidebar remain
// usable while a JVM, Electron app, or shell launcher creates its first window.
func (m *Manager) launch(ctx context.Context, o *owner, ownerID string, req Request) (any, error) {
	originalArgs := append([]string(nil), req.Args...)
	builtin := ""
	if req.Path == "feather:files" || req.Path == "feather:editor" {
		builtin = req.Path
		if req.Package != "" {
			return nil, fmt.Errorf("built-in desktop apps do not accept a package directory")
		}
		var err error
		req.Path, err = nativeHostExecutable(ctx)
		if err != nil {
			return nil, err
		}
		req.Args = append([]string{"--" + builtin[len("feather:"):]}, req.Args...)
	}
	var storage string
	var savedApp SavedApp
	var saved = req.savedSession
	committed := false
	defer func() {
		if !committed {
			saved.close()
		}
	}()
	isDesktop := req.Action == "desktop"
	if isDesktop {
		if req.Desktop != "" || req.Path != "" || req.Package != "" || len(req.Args) != 0 {
			return nil, fmt.Errorf("desktop creates an empty session; use launch with desktop to open apps")
		}
		if req.Width == 0 {
			req.Width = 1280
		}
		if req.Height == 0 {
			req.Height = 800
		}
		if req.Width < 640 || req.Width > 4096 || req.Height < 480 || req.Height > 4096 {
			return nil, fmt.Errorf("desktop dimensions must be 640–4096 by 480–4096")
		}
		var err error
		req.Path, req.Args, err = desktopShellLaunch(ctx, req.Width, req.Height)
		if err != nil {
			return nil, err
		}
	}
	if req.Path == "" {
		return nil, fmt.Errorf("launch requires executable path")
	}
	mode := req.Mode
	if mode == "" {
		mode = "isolated"
	}
	if mode != "isolated" {
		return nil, fmt.Errorf("App Lab supports isolated launches only")
	}
	ctx, cancel := context.WithTimeout(ctx, launchTimeout(req))
	defer cancel()
	if req.Package != "" {
		var err error
		req.Package, err = filepath.Abs(req.Package)
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(req.Path) {
			req.Path = filepath.Join(req.Package, req.Path)
		}
	}
	req.Path = nativeLaunchPath(req.Path, mode)
	before := windowHandles()
	var parent *instanceInternal
	if req.Desktop != "" {
		parent, _ = m.instanceFor(o, req.Desktop)
		if parent == nil || parent.Kind != "desktop" || parent.desktop == nil || parent.retired.Load() {
			return nil, fmt.Errorf("desktop %q is not an open desktop owned by this connection", req.Desktop)
		}
	}
	var parentDesktop *privateDesktop
	if parent != nil {
		parentDesktop = parent.desktop
	}
	if isDesktop {
		if saved == nil {
			var err error
			saved, err = openSavedSession("", req.Name, req.Width, req.Height)
			if err != nil {
				return nil, fmt.Errorf("save desktop: %w", err)
			}
		}
		storage = filepath.Join(saved.dir, "desktop")
	} else if parent != nil && parent.saved != nil {
		source, err := exec.LookPath(req.Path)
		if err != nil {
			return nil, err
		}
		source, err = filepath.Abs(source)
		if err != nil {
			return nil, err
		}
		if builtin != "" {
			// Resume resolves bundled apps against the current installation,
			// rather than persisting a versioned native-helper filename.
			source = builtin
		}
		savedApp, err = parent.saved.reserveApp(source, originalArgs, req.Package, req.savedApp)
		if err != nil {
			return nil, err
		}
		defer parent.saved.releaseApp(savedApp.ID)
		storage = filepath.Join(parent.saved.dir, "apps", savedApp.ID)
	}
	cmd, desktop, pid, err := startHostedAppWithStorage(ctx, req.Path, nativeLaunchArgs(req.Path, req.Args), mode, req.Package, parentDesktop, isDesktop, storage)
	if err != nil {
		return nil, fmt.Errorf("launch %q: %w", req.Path, err)
	}
	defer func() {
		if !committed {
			if cmd != nil {
				_ = cmd.Process.Kill()
			}
			desktop.close()
		}
	}()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	var hwnd nativeHandle
	var title string
	for hwnd == 0 {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("launch window: %w", err)
		}
		if desktop != nil {
			hwnd, title, _ = desktop.findWindow()
			if hwnd == 0 && !desktop.hasProcesses() {
				return nil, fmt.Errorf("launched process exited without a private App Lab window%s. Existing desktop apps were not attached", desktop.startupDetails(ctx))
			}
		} else {
			hwnd, title, _ = findLaunchedWindow(pid, before)
		}
		if hwnd != 0 {
			break
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("launch window: %w", ctx.Err())
		case <-ticker.C:
		}
	}
	inst := &instanceInternal{Instance: Instance{
		Mode: mode,
		ID:   "a" + strconv.Itoa(int(m.nextInst.Add(1))), Owner: ownerID, Label: o.label,
		Name: filepath.Base(req.Path), Title: title, PID: windowPID(hwnd), HWND: uintptr(hwnd),
		Active: true, StartedAt: time.Now(),
	}, cmd: cmd, desktop: desktop, targetHWND: hwnd, capCtx: newCaptureContext(), launchPID: pid, beforeWindows: before}
	if desktop != nil {
		inst.Desktop = desktop.name
		inst.TemporaryProfile = true
		registerWorkerDesktop(uintptr(hwnd), desktop)
	}
	inst.Isolation = desktopIsolation(desktop)
	if builtin == "feather:files" {
		inst.Name = "Files"
	} else if builtin == "feather:editor" {
		inst.Name = "Text editor"
	}
	if isDesktop {
		inst.Kind, inst.Name, inst.Title = "desktop", "Desktop", "Desktop"
		inst.saved, inst.SessionID, inst.Title = saved, saved.meta.ID, saved.meta.Name
		registerDesktopSurface(uintptr(hwnd), desktop)
	} else {
		inst.DesktopID = req.Desktop
		if parent != nil {
			inst.SessionID, inst.savedAppID = parent.SessionID, savedApp.ID
		}
	}
	inst.DataDir = desktopDataDir(desktop)
	if mode == "isolated" {
		inst.TemporaryProfile = true
	}
	o.mu.Lock()
	if err := o.ctx.Err(); err != nil {
		o.mu.Unlock()
		return nil, err
	}
	if err := claimWindow(inst); err != nil {
		o.mu.Unlock()
		return nil, err
	}
	if parent != nil && (o.instances[req.Desktop] != parent || parent.Closing || parent.retired.Load()) {
		releaseWindow(inst)
		o.mu.Unlock()
		return nil, fmt.Errorf("desktop closed during launch")
	}
	if desktop == nil {
		isolateWindow(hwnd, m.parentHWND)
	}
	o.instances[inst.ID] = inst
	if parent != nil {
		fitDesktopApp(parent.HWND, inst.HWND, len(o.order)-1)
		if savedApp.Bounds != nil {
			b := savedApp.Bounds
			_ = desktopWindowAction(parent.desktop, Request{Handle: inst.HWND, Property: "move", X: float64(b.X), Y: float64(b.Y), Width: b.Width, Height: b.Height})
		}
		if parent.saved != nil {
			parent.saved.mu.Lock()
			savedApp.Stopped = false
			found := false
			for i, entry := range parent.saved.meta.Apps {
				if entry.ID == savedApp.ID {
					parent.saved.meta.Apps[i] = savedApp
					found = true
					break
				}
			}
			if !found {
				parent.saved.meta.Apps = append(parent.saved.meta.Apps, savedApp)
			}
			_ = writeDesktopSession(parent, parent.saved)
			parent.saved.mu.Unlock()
		}
	}
	o.order = append(o.order, inst.ID)
	o.active = inst.ID
	if parent != nil {
		setDesktopActive(parent.HWND, inst.HWND)
		checkpointSessionLocked(o, parent)
	}
	o.publishSnapshot()
	// Pollers can update metadata as soon as this instance is published.
	// Return a value copied while holding the same lock as those updates.
	launched := inst.Instance
	o.mu.Unlock()
	committed = true
	if isDesktop {
		m.serveDesktopShell(o, inst)
	}
	if parent != nil {
		refreshDesktopShell(parent)
	}
	if m.OnChange != nil {
		m.OnChange(ownerID, "launch")
	}
	if req.Observe || req.Ready != "" {
		result := map[string]any{"instance": launched}
		if req.Ready != "" {
			ready, readyErr := m.do(ctx, o, Request{Action: "expect", App: inst.ID, Target: req.Ready, Property: "enabled", Text: "true", TimeoutMs: 5000})
			result["ready"] = ready
			if readyErr != nil {
				// Launch succeeded. Preserve the instance and the read failure;
				// another launch could duplicate the app or lose its current state.
				result["readyError"] = readyErr.Error()
			}
		}
		// Startup may expose only the window before the renderer's controls.
		// Poll reads here so launch + useful discovery take one agent round trip.
		observeCtx, observeCancel := context.WithTimeout(ctx, 5*time.Second)
		defer observeCancel()
		for {
			value, inspectErr := m.do(observeCtx, o, Request{Action: "snapshot", App: inst.ID, Overview: req.Overview, Compact: req.Compact, MaxElements: req.MaxElements})
			if inspectErr != nil {
				result["observationError"] = inspectErr.Error()
				break
			}
			result["observation"] = value
			if value.(map[string]any)["matched"].(int) > 1 {
				if req.Ready == "" {
					settled, settleErr := m.observeSettled(observeCtx, o, Request{Action: "snapshot", App: inst.ID, Overview: req.Overview, Compact: req.Compact, MaxElements: req.MaxElements})
					if settleErr != nil {
						result["observationError"] = settleErr.Error()
					} else {
						result["observation"] = settled
					}
				}
				break
			}
			select {
			case <-observeCtx.Done():
				result["observationError"] = "startup controls not ready; use wait for the needed control on this app ID"
				return result, nil
			case <-time.After(50 * time.Millisecond):
			}
		}
		return result, nil
	}
	return launched, nil
}
