//go:build windows

package apphost

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Native workers use redirected stdio, so they need no console at all.
// HideWindow alone still allocates a conhost for every resident worker.
func configureNativeWorker(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
}
