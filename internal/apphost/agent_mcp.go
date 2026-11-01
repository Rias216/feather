package apphost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var agentConfigMu sync.Mutex

// ConfigureAgentMCP adds the App Lab connection at the harness boundary. No
// credentials go into argv, project files or a shared global configuration.
// The returned argv/env are launch-only; callers retain the user's original
// spec so a restart gets a fresh owner connection.
func ConfigureAgentMCP(argv []string, env map[string]string) ([]string, error) {
	if len(argv) == 0 {
		return argv, nil
	}
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(argv[0])), filepath.Ext(argv[0]))
	helper := env["FEATHER_APP_HELPER"]
	if helper == "" {
		return argv, nil
	}
	switch name {
	case "codex":
		return configureCodexMCP(argv, helper), nil
	case "opencode":
		// OpenCode 2's shared background service retains the first process's
		// environment. A private runner keeps concurrent panes on their own owner.
		for _, arg := range argv[1:] {
			if arg == "--server" || strings.HasPrefix(arg, "--server=") {
				return argv, nil
			}
		}
		// Management commands use the user's existing service/configuration.
		if len(argv) > 1 && !strings.HasPrefix(argv[1], "-") && argv[1] != "run" && argv[1] != "mini" {
			if _, err := os.Stat(argv[1]); err != nil {
				return argv, nil
			}
		}
		content := agentEnv(env, "OPENCODE_CONFIG_CONTENT")
		settings := map[string]any{}
		if strings.TrimSpace(content) != "" {
			if err := json.Unmarshal([]byte(content), &settings); err != nil {
				return argv, fmt.Errorf("cannot merge OPENCODE_CONFIG_CONTENT: %w", err)
			}
		}
		if settings == nil {
			return argv, fmt.Errorf("OpenCode inline configuration must be an object")
		}
		servers, ok := settings["mcp"].(map[string]any)
		if !ok && settings["mcp"] != nil {
			return argv, fmt.Errorf("OpenCode mcp configuration must be an object")
		}
		if servers == nil {
			servers = map[string]any{}
			settings["mcp"] = servers
		}
		// Also preserve OpenCode 2's canonical mcp.servers representation.
		if nested, exists := servers["servers"]; exists {
			var ok bool
			servers, ok = nested.(map[string]any)
			if !ok {
				return argv, fmt.Errorf("OpenCode mcp.servers configuration must be an object")
			}
		}
		connection := map[string]string{}
		for _, key := range []string{"FEATHER_APP_URL", "FEATHER_APP_TOKEN", "FEATHER_APP_HELPER"} {
			connection[key] = env[key]
		}
		servers["feather_app"] = map[string]any{"type": "local", "command": []string{helper, "app", "mcp"}, "enabled": true, "environment": connection}
		raw, err := json.Marshal(settings)
		if err != nil {
			return argv, err
		}
		env["OPENCODE_CONFIG_CONTENT"] = string(raw)
		for _, arg := range argv[1:] {
			if arg == "--standalone" {
				return argv, nil
			}
		}
		return append(append([]string(nil), argv...), "--standalone"), nil
	case "agy":
		root := agentEnv(env, "ANTIGRAVITY_GEMINI_DIR")
		if root == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return argv, err
			}
			root = filepath.Join(home, ".gemini")
		}
		return argv, configureAGYMCP(filepath.Join(root, "config", "mcp_config.json"), helper)
	}
	return argv, nil
}

// Codex's shared daemon can predate Feather and retain another process's
// environment. A private daemon keeps each pane's owner connection local.
// Override only this launch's MCP entry, forwarding names rather than secrets.
func configureCodexMCP(argv []string, helper string) []string {
	for _, arg := range argv[1:] {
		if arg == "--" {
			break
		}
		if arg == "--remote" || strings.HasPrefix(arg, "--remote=") {
			return argv
		}
	}
	if len(argv) > 1 {
		switch argv[1] {
		case "agents", "login", "logout", "mcp", "plugin", "app-server", "remote-control", "app", "completion", "update", "doctor", "sandbox", "debug", "apply", "queue", "archive", "delete", "migrate-rollouts", "migrate-nfs-db", "unarchive", "cloud", "exec-server", "features", "help":
			return argv
		}
	}
	command, _ := json.Marshal(helper)
	entry := "mcp_servers.feather_app={command=" + string(command) + ",args=[\"app\",\"mcp\"],env_vars=[\"FEATHER_APP_URL\",\"FEATHER_APP_TOKEN\",\"FEATHER_APP_HELPER\"],enabled=true,required=true}"
	prefix := []string{argv[0]}
	private, configured := false, false
	for i, arg := range argv[1:] {
		if arg == "--" {
			break
		}
		if arg == "--no-daemon" {
			private = true
		}
		if arg == "-c="+entry || arg == "--config="+entry || (arg == "-c" || arg == "--config") && i+2 < len(argv) && argv[i+2] == entry {
			configured = true
		}
	}
	if !private {
		prefix = append(prefix, "--no-daemon")
	}
	if !configured {
		prefix = append(prefix, "-c", entry)
	}
	if len(prefix) == 1 {
		return argv
	}
	return append(prefix, argv[1:]...)
}

func agentEnv(env map[string]string, name string) string {
	for key, value := range env {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return os.Getenv(name)
}

func configureAGYMCP(path, helper string) error {
	agentConfigMu.Lock()
	defer agentConfigMu.Unlock()
	previous, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	config := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(previous)) != 0 {
		if err := json.Unmarshal(previous, &config); err != nil {
			return fmt.Errorf("cannot merge AGY MCP configuration: %w", err)
		}
	}
	if config == nil {
		return fmt.Errorf("AGY MCP configuration must be an object")
	}
	servers := map[string]json.RawMessage{}
	if raw := config["mcpServers"]; raw != nil {
		if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
			return fmt.Errorf("AGY mcpServers must be an object")
		}
	}
	entry, _ := json.Marshal(map[string]any{"command": helper, "args": []string{"app", "mcp"}})
	if old := servers["feather_app"]; old != nil {
		var existing struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}
		if json.Unmarshal(old, &existing) != nil || len(existing.Args) != 2 || existing.Args[0] != "app" || existing.Args[1] != "mcp" || !strings.HasPrefix(strings.ToLower(filepath.Base(existing.Command)), "feather") {
			return fmt.Errorf("AGY already has a different feather-app MCP server; rename that entry to enable App Lab")
		}
		if bytes.Equal(old, entry) {
			return nil
		}
	}
	servers["feather_app"] = entry
	config["mcpServers"], _ = json.Marshal(servers)
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if bytes.Equal(previous, raw) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".feather-mcp-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	_, writeErr := file.Write(raw)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}
