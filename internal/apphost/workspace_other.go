//go:build !windows

package apphost

import (
	"context"
	"fmt"
	"os/exec"
)

func desktopFocusedWindow(uintptr, string, map[string]any)    {}
func desktopKeyboardWindow(hwnd uintptr) uintptr              { return hwnd }
func desktopCancelClose(uintptr)                              {}
func windowClientSize(nativeHandle) (int, int)                { return 0, 0 }
func constrainDesktopWindows(*privateDesktop, int, int) error { return nil }
func desktopSetTheme(uintptr, []string) error                 { return fmt.Errorf("desktop themes require Windows") }
func setDesktopActive(uintptr, uintptr)                       {}
func (*Manager) serveDesktopShell(*owner, *instanceInternal)  {}
func refreshDesktopShell(*instanceInternal)                   {}
func desktopShortcut(uintptr, string) (bool, error)           { return false, nil }

func desktopShellLaunch(context.Context, int, int) (string, []string, error) {
	return "", nil, fmt.Errorf("desktop sessions require Windows")
}
func registerDesktopSurface(uintptr, *privateDesktop)         {}
func desktopPayload(uintptr, map[string]any)                  {}
func desktopCursor(_ uintptr, cursor *AppPointer) *AppPointer { return cursor }
func fitDesktopApp(uintptr, uintptr, int)                     {}
func (*privateDesktop) windows() []DesktopWindow              { return nil }
func desktopWindowAction(*privateDesktop, Request) error {
	return fmt.Errorf("desktop sessions require Windows")
}
func startHostedAppInDesktop(ctx context.Context, path string, args []string, mode, pkg string, parent *privateDesktop, session bool) (*exec.Cmd, *privateDesktop, int, error) {
	return startHostedAppWithPackage(ctx, path, args, mode, pkg)
}

func startHostedAppWithStorage(ctx context.Context, path string, args []string, mode, pkg string, parent *privateDesktop, session bool, storage string) (*exec.Cmd, *privateDesktop, int, error) {
	return startHostedAppWithPackage(ctx, path, args, mode, pkg)
}
