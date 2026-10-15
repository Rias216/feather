// Detach policy for window mode, shared by every platform.
//
// Window mode releases the calling terminal and ignores its Ctrl+C, as when
// double-clicking run.bat. It hands itself to a detached copy and the attached
// parent exits at once. The terminal UI stays attached to its console. Windows
// still records process ancestry; detaching does not set Task Manager grouping.
package main

import "os"

// detachedEnv marks a process that has already been detached. It is set on
// the detached child's environment and consumed there, so panes it spawns
// later do not inherit it. Setting it by hand keeps the old blocking
// behaviour: the GUI stays attached to the calling console, which scripts or
// tests that wait on the process may want.
const detachedEnv = "FEATHER_DETACHED"

// detachRequested reports whether window mode should hand itself to a
// detached copy. Anything that prints to this console — help, version, ls,
// init, the browser/app helpers, and the whole terminal UI — never detaches.
func detachRequested(gui bool) bool {
	return gui && os.Getenv(detachedEnv) == ""
}
