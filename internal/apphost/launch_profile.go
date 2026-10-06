package apphost

import (
	"fmt"
	"os"
	"strings"
)

// A private desktop does not isolate Chromium/Electron's profile or singleton
// lock. Give each isolated launch its own profile before the process starts.
// An explicit profile belongs to the caller and must never be removed by us.
func privateLaunchArgs(path string, args []string, mode string) ([]string, string, error) {
	if mode != "isolated" || !isChromiumApp(path) {
		return args, "", nil
	}
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--user-data-dir" {
			if i+1 == len(args) || args[i+1] == "" || strings.HasPrefix(args[i+1], "--") {
				return nil, "", fmt.Errorf("isolated launch requires a nonempty --user-data-dir")
			}
			return args, "", nil
		}
		if strings.HasPrefix(arg, "--user-data-dir=") {
			if strings.TrimPrefix(arg, "--user-data-dir=") == "" {
				return nil, "", fmt.Errorf("isolated launch requires a nonempty --user-data-dir")
			}
			return args, "", nil
		}
	}
	profile, err := os.MkdirTemp("", "feather-app-profile-")
	if err != nil {
		return nil, "", fmt.Errorf("create private app profile: %w", err)
	}
	return append([]string{"--user-data-dir=" + profile}, args...), profile, nil
}
