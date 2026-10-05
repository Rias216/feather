//go:build windows

package apphost

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

var (
	modWtsapi32 = syscall.NewLazyDLL("wtsapi32.dll")

	procWTSIsChildSessionsEnabled = modWtsapi32.NewProc("WTSIsChildSessionsEnabled")
	procWTSEnableChildSessions    = modWtsapi32.NewProc("WTSEnableChildSessions")
	procWTSGetChildSessionId      = modWtsapi32.NewProc("WTSGetChildSessionId")
)

// ChildSessionStatus reports whether Windows child sessions are supported,
// enabled, and active on this machine.
type ChildSessionStatus struct {
	Supported          bool   `json:"supported"`
	Enabled            bool   `json:"enabled"`
	ActiveSessionID    uint32 `json:"activeSessionId,omitempty"`
	RegistryConfigured bool   `json:"registryConfigured"`
	Message            string `json:"message"`
}

// GetChildSessionStatus checks the current child session configuration via
// wtsapi32.dll and the Terminal Server registry settings.
func GetChildSessionStatus() ChildSessionStatus {
	status := ChildSessionStatus{}
	if err := modWtsapi32.Load(); err != nil {
		status.Message = "Remote Desktop Services API (wtsapi32.dll) not available"
		return status
	}
	if err := procWTSIsChildSessionsEnabled.Find(); err != nil {
		status.Message = "Child Sessions API not supported on this Windows edition"
		return status
	}
	status.Supported = true

	var enabled uint32
	ret, _, _ := procWTSIsChildSessionsEnabled.Call(uintptr(unsafe.Pointer(&enabled)))
	status.Enabled = ret != 0 && enabled != 0

	var sessID uint32
	if procWTSGetChildSessionId.Find() == nil {
		retSess, _, _ := procWTSGetChildSessionId.Call(uintptr(unsafe.Pointer(&sessID)))
		if retSess != 0 && sessID != 0 {
			status.ActiveSessionID = sessID
		}
	}

	// Check registry setting: HKLM\SYSTEM\CurrentControlSet\Control\Terminal Server\fEnableChildSessions
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Terminal Server`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		val, _, err := k.GetIntegerValue("fEnableChildSessions")
		if err == nil && val == 1 {
			status.RegistryConfigured = true
		}
	}

	if status.Enabled {
		if status.ActiveSessionID != 0 {
			status.Message = fmt.Sprintf("Child sessions enabled and active (Session ID %d)", status.ActiveSessionID)
		} else {
			status.Message = "Child sessions are enabled on this system"
		}
	} else if status.RegistryConfigured {
		status.Message = "Child sessions configured in registry; system restart or Terminal Services refresh needed"
	} else {
		status.Message = "Child sessions supported but not enabled; run 'feather app session-enable' to enable"
	}

	return status
}

// EnableChildSessions attempts to turn on child sessions using WTSEnableChildSessions.
// If the caller lacks administrative privileges, it prompts for elevation via UAC.
func EnableChildSessions() (map[string]any, error) {
	if procWTSEnableChildSessions.Find() != nil {
		return nil, fmt.Errorf("WTSEnableChildSessions not supported on this Windows edition")
	}

	// Try direct API call first in case the process is already elevated.
	ret, _, _ := procWTSEnableChildSessions.Call(1)
	if ret != 0 {
		return map[string]any{"enabled": true, "message": "Child sessions enabled successfully via API"}, nil
	}

	// Launch elevated PowerShell script to set the registry key and call WTSEnableChildSessions(true).
	psScript := `Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server' -Name fEnableChildSessions -Value 1 -Type DWord; ` +
		`$sig = @'` + "\r\n" +
		`[DllImport("wtsapi32.dll", SetLastError=true)]` + "\r\n" +
		`public static extern bool WTSEnableChildSessions(bool bEnable);` + "\r\n" +
		`'@; ` +
		`$wts = Add-Type -MemberDefinition $sig -Name WtsApi -Namespace FeatherWts -PassThru; ` +
		`$wts::WTSEnableChildSessions($true)`

	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf("Start-Process powershell.exe -Verb RunAs -Wait -ArgumentList \"-NoProfile -NonInteractive -Command \\\"%s\\\"\"", psScript))
	cmd.SysProcAttr = execHideWindow()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("elevated enable failed (%v): %s", err, string(out))
	}

	status := GetChildSessionStatus()
	return map[string]any{
		"enabled":            status.Enabled,
		"registryConfigured": status.RegistryConfigured,
		"message":            status.Message,
	}, nil
}
