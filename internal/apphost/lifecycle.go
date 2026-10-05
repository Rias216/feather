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
	inst.mu.Lock()
	defer inst.mu.Unlock()
	defer releaseWindow(inst)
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
}

// Detach relinquishes ownership without closing even a launched application.
func detachInstance(inst *instanceInternal) {
	inst.retired.Store(true)
	inst.mu.Lock()
	defer inst.mu.Unlock()
	defer releaseWindow(inst)
	_ = undockWindow(inst.targetHWND)
	releaseUIA(uintptr(inst.targetHWND))
	if inst.capCtx != nil {
		inst.capCtx.close()
	}
}

// Launch waits outside the registry lock. Existing apps and the sidebar remain
// usable while a JVM, Electron app, or shell launcher creates its first window.
func (m *Manager) launch(ctx context.Context, o *owner, ownerID string, req Request) (any, error) {
	if req.Path == "" {
		return nil, fmt.Errorf("launch requires executable path")
	}
	before := windowHandles()
	cmd := exec.Command(req.Path, nativeLaunchArgs(req.Path, req.Args)...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("launch %q: %w", req.Path, err)
	}
	go func() { _ = cmd.Wait() }()
	committed := false
	defer func() {
		if !committed {
			_ = cmd.Process.Kill()
		}
	}()
	timeout := 15 * time.Second
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	var hwnd nativeHandle
	var title string
	for hwnd == 0 {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("launch window: %w", err)
		}
		hwnd, title, _ = findLaunchedWindow(cmd.Process.Pid, req.Path, before)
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
		ID: "a" + strconv.Itoa(int(m.nextInst.Add(1))), Owner: ownerID, Label: o.label,
		Name: filepath.Base(req.Path), Title: title, PID: windowPID(hwnd), HWND: uintptr(hwnd),
		Active: true, StartedAt: time.Now(),
	}, cmd: cmd, targetHWND: hwnd, capCtx: newCaptureContext()}
	o.mu.Lock()
	if err := o.ctx.Err(); err != nil {
		o.mu.Unlock()
		return nil, err
	}
	if err := claimWindow(inst); err != nil {
		o.mu.Unlock()
		return nil, err
	}
	isolateWindow(hwnd, m.parentHWND)
	o.instances[inst.ID] = inst
	o.order = append(o.order, inst.ID)
	o.active = inst.ID
	o.publishSnapshot()
	o.mu.Unlock()
	committed = true
	if m.OnChange != nil {
		m.OnChange(ownerID, "launch")
	}
	return inst.Instance, nil
}
