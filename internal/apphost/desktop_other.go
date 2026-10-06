//go:build !windows

package apphost

import (
	"fmt"
	"os/exec"
)

type privateDesktop struct{ name, profile string }

func (*privateDesktop) close()             {}
func (*privateDesktop) hasProcesses() bool { return false }
func (*privateDesktop) findWindow() (nativeHandle, string, error) {
	return 0, "", fmt.Errorf("private desktops require Windows")
}
func startHostedApp(string, []string, string) (*exec.Cmd, *privateDesktop, int, error) {
	return nil, nil, 0, fmt.Errorf("native apps require Windows")
}
func windowDesktopName(uintptr) string               { return "" }
func registerWorkerDesktop(uintptr, *privateDesktop) {}
