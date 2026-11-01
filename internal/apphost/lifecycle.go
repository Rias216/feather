package apphost

import (
	"context"
	"fmt"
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
		if inst.targetHWND != 0 {
			inst.Title = windowTitle(inst.targetHWND)
		}
		inst.missingWindowSince = time.Time{}
		return true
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
	cmd, desktop, pid, err := startHostedAppWithPackage(ctx, req.Path, nativeLaunchArgs(req.Path, req.Args), mode, req.Package)
	if err != nil {
		return nil, fmt.Errorf("launch %q: %w", req.Path, err)
	}
	committed := false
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
	if desktop == nil {
		isolateWindow(hwnd, m.parentHWND)
	}
	o.instances[inst.ID] = inst
	o.order = append(o.order, inst.ID)
	o.active = inst.ID
	o.publishSnapshot()
	o.mu.Unlock()
	committed = true
	if m.OnChange != nil {
		m.OnChange(ownerID, "launch")
	}
	if req.Observe || req.Ready != "" {
		result := map[string]any{"instance": inst.Instance}
		if req.Ready != "" {
			ready, readyErr := m.Do(ctx, ownerID, Request{Action: "expect", App: inst.ID, Target: req.Ready, Property: "enabled", Text: "true", TimeoutMs: 5000})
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
			value, inspectErr := m.Do(observeCtx, ownerID, Request{Action: "snapshot", App: inst.ID, Overview: req.Overview, Compact: req.Compact, MaxElements: req.MaxElements})
			if inspectErr != nil {
				result["observationError"] = inspectErr.Error()
				break
			}
			result["observation"] = value
			if value.(map[string]any)["matched"].(int) > 1 {
				if req.Ready == "" {
					settled, settleErr := m.observeSettled(observeCtx, ownerID, Request{Action: "snapshot", App: inst.ID, Overview: req.Overview, Compact: req.Compact, MaxElements: req.MaxElements})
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
	return inst.Instance, nil
}
