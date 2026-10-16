//go:build !windows

package gui

import "github.com/wailsapp/wails/v3/pkg/application"

func desktopOptions() (application.WindowsOptions, error) {
	return application.WindowsOptions{}, nil
}
