//go:build !windows

package apphost

import "fmt"

// ChildSessionStatus reports whether Windows child sessions are supported,
// enabled, and active on this machine.
type ChildSessionStatus struct {
	Supported          bool   `json:"supported"`
	Enabled            bool   `json:"enabled"`
	ActiveSessionID    uint32 `json:"activeSessionId,omitempty"`
	RegistryConfigured bool   `json:"registryConfigured"`
	Message            string `json:"message"`
}

// GetChildSessionStatus checks the current child session configuration.
func GetChildSessionStatus() ChildSessionStatus {
	return ChildSessionStatus{
		Supported: false,
		Enabled:   false,
		Message:   "Child sessions are only supported on Windows",
	}
}

// EnableChildSessions is not supported on non-Windows platforms.
func EnableChildSessions() (map[string]any, error) {
	return nil, fmt.Errorf("child sessions are only supported on Windows")
}
