//go:build windows

package apphost

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppStartupOutputIsBoundedAndKeepsNewestData(t *testing.T) {
	var trace appStartupTrace
	_, _ = trace.Write([]byte(strings.Repeat("old", appStartupTailLimit)))
	_, _ = trace.Write([]byte("new diagnostic"))
	if len(trace.tail) != appStartupTailLimit || !strings.HasSuffix(string(trace.tail), "new diagnostic") {
		t.Fatal("startup trace lost its bound or newest message")
	}
}

func TestPrivateDiagnosticsStayOwnerScopedAndDoNotWaitForUI(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("requires App Lab fixture")
	}
	m := NewManager()
	defer m.Close()
	m.Register("diagnostic-owner", "test")
	m.Register("other-owner", "test")
	value, err := m.Do(t.Context(), "diagnostic-owner", Request{Action: "launch", Path: fixture})
	if err != nil {
		t.Fatal(err)
	}
	app := value.(Instance)
	o := m.owners["diagnostic-owner"]
	inst, _ := m.instanceFor(o, app.ID)
	inst.desktop.trace.Write([]byte("owner-private startup error"))
	inst.mu.Lock()
	defer inst.mu.Unlock()
	// Do not inspect controls: the diagnostic must remain fast and return while
	// the launcher's exit channel remains open.
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	value, err = m.Do(ctx, "diagnostic-owner", Request{Action: "diagnostics", App: inst.ID})
	if err != nil {
		t.Fatal(err)
	}
	result := value.(map[string]any)
	if result["output"] != "owner-private startup error" || result["launcherExited"] != false {
		t.Fatal(result)
	}
	if _, err := m.Do(ctx, "other-owner", Request{Action: "diagnostics", App: inst.ID}); err == nil {
		t.Fatal("another owner read the app's output")
	}
}

func TestPrivateFailedLaunchReportsExitCodeAndOutput(t *testing.T) {
	m := NewManager()
	defer m.Close()
	m.Register("startup-trace", "test")
	_, err := m.Do(t.Context(), "startup-trace", Request{Action: "launch", Path: filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"), Args: []string{"/d", "/s", "/c", "echo isolated-startup-probe 1>&2 & exit /b 37"}})
	if err == nil || !strings.Contains(err.Error(), "0x00000025") || !strings.Contains(err.Error(), "isolated-startup-probe") {
		t.Fatal("launch failure omitted the process diagnostic", err)
	}
}
