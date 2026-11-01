//go:build windows

package apphost

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateDiscordUsesFreshLocalModulesWithoutChangingInstallation(t *testing.T) {
	source := filepath.Join(t.TempDir(), "app-1.2.3")
	write := func(path, value string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	exe := filepath.Join(source, "DiscordCanary.exe")
	info := filepath.Join(source, "resources", "build_info.json")
	original := `{"releaseChannel":"canary","version":"1.2.3","disableUpdater":false}`
	write(exe, "test executable")
	write(info, original)
	for path, value := range map[string]string{
		"discord_desktop_core-1/discord_desktop_core/core.asar": "old core",
		"discord_desktop_core-2/discord_desktop_core/core.asar": "new core",
		"discord_voice-3/discord_voice/voice.node":              "voice",
	} {
		write(filepath.Join(source, "modules", path), value)
	}
	c, err := createPrivateWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	copy, err := c.executable(t.Context(), exe, source)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.prepareDiscordRuntime(copy); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(info); err != nil || string(raw) != original {
		t.Fatal("host build information changed", err)
	}
	for path, want := range map[string]string{
		filepath.Join(source, "modules/discord_desktop_core-2/discord_desktop_core/core.asar"): "new core",
		filepath.Join(c.state, "RuntimeModules/discord_desktop_core/core.asar"):                "new core",
		filepath.Join(c.state, "RuntimeModules/discord_voice/voice.node"):                      "voice",
	} {
		if raw, err := os.ReadFile(path); err != nil || string(raw) != want {
			t.Fatal("source or private module differs", path, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(copy), "resources/build_info.json"))
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if config["disableUpdater"] != true || config["localModulesRoot"] != filepath.Join(c.state, "RuntimeModules") {
		t.Fatal("private runtime is not self-contained", config)
	}
	settings, err := os.ReadFile(filepath.Join(c.state, "AppData/Roaming/discordcanary/settings.json"))
	if err != nil || !strings.Contains(string(settings), `"SKIP_HOST_UPDATE":true`) {
		t.Fatal("fresh private settings missing", err)
	}
	if err := c.prepareDiscordRuntime(exe); err == nil {
		t.Fatal("runtime adapter accepted the host installation")
	}
	if raw, _ := os.ReadFile(info); string(raw) != original {
		t.Fatal("host was modified by rejected adapter request")
	}
}
