//go:build windows

package apphost

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var discordModuleDirectory = regexp.MustCompile(`^(discord_[a-z0-9_]+)-([0-9]+)$`)

// Use Discord's supported local-module configuration in its disposable copy.
// No host profile or installation metadata is needed, and its native updater
// cannot coordinate updates with the user's running desktop installation.
func (c *privateWorkspace) prepareDiscordRuntime(executable string) error {
	switch strings.ToLower(filepath.Base(executable)) {
	case "discord.exe", "discordcanary.exe", "discordptb.exe":
	default:
		return nil
	}
	version := filepath.Dir(executable)
	infoPath := filepath.Join(version, "resources", "build_info.json")
	raw, err := os.ReadFile(infoPath)
	if os.IsNotExist(err) {
		return nil
	} // standalone native fixtures with this name
	if err != nil {
		return err
	}
	if !pathWithin(c.root, executable) {
		return fmt.Errorf("Discord requires an application package copied into its private workspace")
	}
	var info map[string]any
	if err := json.Unmarshal(raw, &info); err != nil {
		return fmt.Errorf("read private Discord build information: %w", err)
	}
	channel, _ := info["releaseChannel"].(string)
	switch channel {
	case "stable", "canary", "ptb", "development":
	default:
		return fmt.Errorf("unsupported Discord release channel %q", channel)
	}
	entries, err := os.ReadDir(filepath.Join(version, "modules"))
	if err != nil {
		return fmt.Errorf("Discord's package must include its installed modules: %w", err)
	}
	type module struct {
		version uint64
		path    string
	}
	modules := map[string]module{}
	for _, entry := range entries {
		match := discordModuleDirectory.FindStringSubmatch(entry.Name())
		if !entry.IsDir() || match == nil {
			continue
		}
		number, err := strconv.ParseUint(match[2], 10, 64)
		if err != nil {
			return err
		}
		path := filepath.Join(version, "modules", entry.Name(), match[1])
		if stat, err := os.Stat(path); err != nil || !stat.IsDir() {
			continue
		}
		if previous, ok := modules[match[1]]; !ok || number > previous.version {
			modules[match[1]] = module{number, path}
		}
	}
	if _, ok := modules["discord_desktop_core"]; !ok {
		return fmt.Errorf("Discord's package is missing its installed desktop core")
	}
	moduleRoot := filepath.Join(c.state, "RuntimeModules")
	if err := os.MkdirAll(moduleRoot, 0700); err != nil {
		return err
	}
	for name, module := range modules {
		if err := os.Rename(module.path, filepath.Join(moduleRoot, name)); err != nil {
			return err
		}
	}
	info["disableUpdater"], info["localModulesRoot"] = true, moduleRoot
	raw, err = json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(infoPath, append(raw, '\n'), 0600); err != nil {
		return err
	}
	profile := "discord"
	if channel != "stable" {
		profile += channel
	}
	settings := filepath.Join(c.state, "AppData", "Roaming", profile)
	if err := os.MkdirAll(settings, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(settings, "settings.json"), []byte("{\"SKIP_HOST_UPDATE\":true,\"SKIP_MODULE_UPDATE\":true}\n"), 0600)
}
