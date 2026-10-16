//go:build windows

package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

func desktopOptions() (application.WindowsOptions, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return application.WindowsOptions{}, fmt.Errorf("locate WebView2 profiles: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return application.WindowsOptions{}, err
	}
	// Retain Wails' original profile for the first window so existing local
	// preferences survive. Concurrent instances use additional reusable profiles.
	profile, _, err := reserveWebviewProfile(filepath.Join(dir, filepath.Base(exe)))
	// Keep the noninheritable lease handle open until process exit, just like
	// the process lifetime job. Releasing it when Run returns could let another
	// instance share a browser that our job is still about to terminate.
	return application.WindowsOptions{
		WebviewUserDataPath: profile,
		DisabledFeatures: []string{"msWindowsTaskManager"},
	}, err
}

// WebView2 shares browser processes between hosts using the same profile.
// A lifetime job can only own processes created by its Feather instance: sharing
// would make killing one instance also destroy another instance's renderer.
func reserveWebviewProfile(base string) (string, windows.Handle, error) {
	for slot := 0; ; slot++ {
		profile := base
		if slot > 0 {
			profile += "-" + strconv.Itoa(slot)
		}
		if err := os.MkdirAll(profile, 0700); err != nil {
			return "", 0, fmt.Errorf("create WebView2 profile: %w", err)
		}
		path, err := windows.UTF16PtrFromString(filepath.Join(profile, "feather-instance.lock"))
		if err != nil {
			return "", 0, err
		}
		handle, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE,
			0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			continue
		}
		if err != nil {
			return "", 0, fmt.Errorf("reserve WebView2 profile: %w", err)
		}
		return profile, handle, nil
	}
}
