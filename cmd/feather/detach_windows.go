//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// detachGUI relaunches this executable without a console and reports whether
// the caller must stop: true in the attached parent after the detached copy
// is started (the caller exits, freeing the terminal), false when this process should
// continue attached — either it already is the detached copy, or the relaunch
// failed and an attached window beats no window.
//
// DETACHED_PROCESS gives the child no console at all, so nothing flashes and
// no extra conhost lingers next to the window. CREATE_NEW_PROCESS_GROUP keeps
// the calling terminal's Ctrl+C from reaching the GUI.
func detachGUI() bool {
	if !detachRequested(true) {
		os.Unsetenv(detachedEnv)
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	child := exec.Command(exe, os.Args[1:]...)
	child.Env = append(os.Environ(), detachedEnv+"=1")
	// Standard handles stay disconnected (the null device): inheriting them
	// would keep the caller's pipes open — and spray the window's logs into
	// its terminal — until the window closes. Fatal startup errors still
	// reach the window itself, and FEATHER_DETACHED=1 keeps the old attached
	// behaviour (with its console output) for anyone debugging one.
	child.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := child.Start(); err != nil {
		return false
	}
	// The attached launcher exits immediately and must not retain the detached
	// child's process handle or wait for its lifetime.
	_ = child.Process.Release()
	return true
}
