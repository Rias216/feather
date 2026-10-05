package apphost

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Chromium stops painting windows that are fully offscreen. APP previews keep
// native windows offscreen, so new browser/editor processes must keep painting
// and expose their renderer's controls to UI Automation.
func nativeLaunchArgs(path string, args []string) []string {
	switch strings.ToLower(filepath.Base(path)) {
	case "chrome.exe", "chromium.exe", "msedge.exe", "brave.exe", "code.exe", "discord.exe", "discordcanary.exe", "discordptb.exe":
	default:
		// Electron applications commonly use arbitrary executable names. Detect
		// the adjacent Chromium runtime rather than maintaining an app allowlist.
		resolved, err := exec.LookPath(path)
		if err != nil {
			return args
		}
		dir := filepath.Dir(resolved)
		if _, err := os.Stat(filepath.Join(dir, "resources.pak")); err != nil {
			return args
		}
		if _, err := os.Stat(filepath.Join(dir, "icudtl.dat")); err != nil {
			return args
		}
	}
	var defaults []string
	for _, flag := range []string{"--disable-backgrounding-occluded-windows", "--force-renderer-accessibility"} {
		present := false
		for _, arg := range args {
			if arg == flag || strings.HasPrefix(arg, flag+"=") {
				present = true
				break
			}
		}
		if !present {
			defaults = append(defaults, flag)
		}
	}
	return append(defaults, args...)
}
