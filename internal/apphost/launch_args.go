package apphost

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Squirrel's root executable is a small launcher, not the Electron runtime.
// On a private desktop start the installed runtime directly so rendering and
// accessibility switches reach it. Explicit versioned paths stay unchanged.
func nativeLaunchPath(path, mode string) string {
	if mode != "isolated" {
		return path
	}
	resolved, err := exec.LookPath(path)
	if err != nil {
		return path
	}
	dir := filepath.Dir(resolved)
	if _, err := os.Stat(filepath.Join(dir, "Update.exe")); err != nil {
		return path
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return path
	}
	var best []int
	chosen := path
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "app-") {
			continue
		}
		// Do not guess about prereleases or unrelated directory names.
		parts := strings.Split(strings.TrimPrefix(entry.Name(), "app-"), ".")
		if len(parts) != 3 {
			continue
		}
		version := make([]int, 3)
		valid := true
		for i, part := range parts {
			version[i], err = strconv.Atoi(part)
			if err != nil || version[i] < 0 {
				valid = false
			}
		}
		if !valid {
			continue
		}
		runtimeDir := filepath.Join(dir, entry.Name())
		candidate := filepath.Join(runtimeDir, filepath.Base(resolved))
		for _, name := range []string{candidate, filepath.Join(runtimeDir, "resources.pak"), filepath.Join(runtimeDir, "icudtl.dat")} {
			info, statErr := os.Stat(name)
			if statErr != nil || !info.Mode().IsRegular() {
				valid = false
			}
		}
		if !valid {
			continue
		}
		newer := best == nil
		for i := 0; best != nil && i < 3; i++ {
			if version[i] != best[i] {
				newer = version[i] > best[i]
				break
			}
		}
		if newer {
			best, chosen = version, candidate
		}
	}
	return chosen
}

// Recognize runtimes that support Chromium rendering, accessibility and profile
// switches. Shared detection keeps isolated profiles and UIA flags consistent.
func chromiumRuntimeDirectory(dir string) bool {
	for _, name := range []string{"resources.pak", "icudtl.dat"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func isChromiumApp(path string) bool {
	switch strings.ToLower(filepath.Base(path)) {
	case "chrome.exe", "chromium.exe", "msedge.exe", "brave.exe", "code.exe", "discord.exe", "discordcanary.exe", "discordptb.exe":
	default:
		// Electron applications commonly use arbitrary executable names. Detect
		// the adjacent Chromium runtime rather than maintaining an app allowlist.
		resolved, err := exec.LookPath(path)
		if err != nil {
			return false
		}
		return chromiumRuntimeDirectory(filepath.Dir(resolved))
	}
	return true
}

// Keep offscreen previews painting and expose renderer controls to UIA.
func nativeLaunchArgs(path string, args []string) []string {
	if !isChromiumApp(path) {
		return args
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
