package apphost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

var agentConfigMu sync.Mutex

const agentMCPName = "feather_app"

// ConfigureAgentMCP registers the pane's App Lab server with the local client.
// The client gets credentials from this launch's environment. File-based
// clients store only the server command and environment variable references.
func ConfigureAgentMCP(argv []string, env map[string]string, dir string) ([]string, error) {
	if len(argv) == 0 {
		return argv, nil
	}
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(argv[0])), filepath.Ext(argv[0]))
	helper := env["FEATHER_APP_HELPER"]
	if helper == "" {
		return argv, nil
	}
	end := slices.Index(argv, "--")
	if end == -1 {
		end = len(argv)
	}
	args := argv[1:end]
	if slices.Contains(args, "--help") || slices.Contains(args, "-h") || slices.Contains(args, "--version") {
		return argv, nil
	}
	switch name {
	case "codex":
		return configureCodexMCP(argv, helper), nil
	case "claude":
		return configureClaudeMCP(argv, end, helper), nil
	case "opencode":
		// OpenCode 2's shared background service retains the first process's
		// environment. A private runner keeps concurrent panes on their own owner.
		for _, arg := range args {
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
		for _, key := range agentMCPEnvKeys {
			connection[key] = env[key]
		}
		servers[agentMCPName] = map[string]any{"type": "local", "command": []string{helper, "app", "mcp"}, "enabled": true, "environment": connection}
		raw, err := json.Marshal(settings)
		if err != nil {
			return argv, err
		}
		for key := range env {
			if strings.EqualFold(key, "OPENCODE_CONFIG_CONTENT") {
				delete(env, key)
			}
		}
		env["OPENCODE_CONFIG_CONTENT"] = string(raw)
		if slices.Contains(args, "--standalone") {
			return argv, nil
		}
		return slices.Insert(slices.Clone(argv), end, "--standalone"), nil
	case "agy":
		if len(args) > 0 && slices.Contains([]string{"agent", "agents", "changelog", "help", "install", "mcp", "mic-serve", "models", "plugin", "plugins", "remote-control", "update"}, args[0]) {
			return argv, nil
		}
		root, err := agentProfileDir(env, dir, "ANTIGRAVITY_GEMINI_DIR", ".gemini")
		if err != nil {
			return argv, err
		}
		return argv, configureMCPFile(filepath.Join(root, "config", "mcp_config.json"), agentMCPServer{Command: helper, Args: []string{"app", "mcp"}})
	case "gemini":
		if len(args) > 0 && slices.Contains([]string{"extensions", "mcp", "skills", "hooks"}, args[0]) {
			return argv, nil
		}
		root, err := agentProfileDir(env, dir, "GEMINI_CLI_HOME", "")
		if err != nil {
			return argv, err
		}
		return argv, configureMCPFile(filepath.Join(root, ".gemini", "settings.json"), agentMCPServer{Command: helper, Args: []string{"app", "mcp"}, Env: agentMCPEnvReferences()})
	}
	return argv, nil
}

var agentMCPEnvKeys = []string{"FEATHER_APP_URL", "FEATHER_APP_TOKEN", "FEATHER_APP_HELPER"}

type agentMCPServer struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env,omitempty"`
}

func agentMCPEnvReferences() map[string]string {
	refs := make(map[string]string, len(agentMCPEnvKeys))
	for _, key := range agentMCPEnvKeys {
		refs[key] = "${" + key + "}"
	}
	return refs
}

func configureClaudeMCP(argv []string, end int, helper string) []string {
	if end > 1 && slices.Contains([]string{"attach", "auth", "auto-mode", "doctor", "gateway", "install", "logs", "mcp", "plugin", "plugins", "setup-token", "stop", "kill", "respawn", "rm", "update"}, argv[1]) {
		return argv
	}
	servers := map[string]agentMCPServer{agentMCPName: {Command: helper, Args: []string{"app", "mcp"}, Env: agentMCPEnvReferences()}}
	mcpConfig, _ := json.Marshal(map[string]any{"mcpServers": servers})
	configured := slices.Clone(argv[:end])
	const prompt = "Feather provides an isolated sidebar browser and native app runner for this agent. Read FEATHER_BROWSER_GUIDE or run FEATHER_BROWSER_HELPER with browser --help. Run FEATHER_APP_HELPER with app --help. Connection credentials are inherited; never print or share them."
	hasPrompt := false
	for i, arg := range configured[1:] {
		switch {
		case arg == "--append-system-prompt" && i+2 < len(configured):
			configured[i+2] += "\n" + prompt
		case strings.HasPrefix(arg, "--append-system-prompt="):
			configured[i+1] += "\n" + prompt
		case arg == "--append-system-prompt-file" || strings.HasPrefix(arg, "--append-system-prompt-file="):
		default:
			continue
		}
		hasPrompt = true
		break
	}
	if !hasPrompt {
		configured = append(configured, "--append-system-prompt", prompt)
	}
	configured = append(configured, "--mcp-config", string(mcpConfig))
	return append(configured, argv[end:]...)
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

func agentProfileDir(env map[string]string, dir, key, defaultSubdir string) (string, error) {
	root := agentEnv(env, key)
	if root == "" {
		home, err := os.UserHomeDir()
		return filepath.Join(home, defaultSubdir), err
	}
	if !filepath.IsAbs(root) {
		root = filepath.Join(dir, root)
	}
	return root, nil
}

// Blank comments without moving any JSON offsets, so editing a server entry
// preserves Gemini's comments and the formatting of other settings.
var jsonStringsOrComments = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|//[^\r\n]*|(?s:/\*.*?\*/)`)

func uncommentedJSON(raw []byte) []byte {
	return jsonStringsOrComments.ReplaceAllFunc(raw, func(part []byte) []byte {
		if part[0] == '/' {
			return bytes.Repeat([]byte{' '}, len(part))
		}
		return part
	})
}

type configField struct {
	start, end int
	comma      string
}

func findConfigField(raw []byte, name string) (configField, error) {
	clean := uncommentedJSON(raw)
	if !json.Valid(clean) || bytes.TrimSpace(clean)[0] != '{' {
		return configField{}, fmt.Errorf("configuration must be a JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(clean))
	decoder.Token() // Opening brace. The JSON is already validated.
	end := int(decoder.InputOffset())
	var field configField
	comma := ""
	for decoder.More() {
		key, _ := decoder.Token()
		var value json.RawMessage
		decoder.Decode(&value)
		end = int(decoder.InputOffset())
		if key == name {
			field = configField{start: end - len(value), end: end}
		}
		comma = ","
	}
	if field.end == 0 {
		field = configField{start: end, end: end, comma: comma}
	}
	return field, nil
}

func (f configField) set(raw []byte, name string, value []byte) []byte {
	if f.start == f.end {
		key, _ := json.Marshal(name)
		value = append([]byte(f.comma+"\n  "+string(key)+": "), value...)
	}
	return slices.Replace(slices.Clone(raw), f.start, f.end, value...)
}

func configureMCPFile(path string, entry agentMCPServer) error {
	agentConfigMu.Lock()
	defer agentConfigMu.Unlock()
	previous, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(bytes.TrimSpace(previous)) == 0 {
		previous = []byte("{\n}\n")
	}
	serversField, err := findConfigField(previous, "mcpServers")
	if err != nil {
		return fmt.Errorf("cannot merge %s: %w", path, err)
	}
	servers := previous[serversField.start:serversField.end]
	if len(servers) == 0 {
		servers = []byte("{\n}")
	}
	serverField, err := findConfigField(servers, agentMCPName)
	if err != nil {
		return fmt.Errorf("mcpServers in %s must be an object", path)
	}
	server, _ := json.Marshal(entry)
	if old := servers[serverField.start:serverField.end]; len(old) != 0 {
		var existing agentMCPServer
		if json.Unmarshal(uncommentedJSON(old), &existing) != nil || !slices.Equal(existing.Args, entry.Args) ||
			existing.Command != entry.Command && !strings.HasPrefix(strings.ToLower(filepath.Base(existing.Command)), "feather") {
			return fmt.Errorf("%s already defines a different %s MCP server", path, agentMCPName)
		}
		if existing.Command == entry.Command {
			return nil
		}
		commandField, err := findConfigField(old, "command")
		if err != nil {
			return err
		}
		command, _ := json.Marshal(entry.Command)
		server = commandField.set(old, "command", command)
	}
	raw := serversField.set(previous, "mcpServers", serverField.set(servers, agentMCPName, server))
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
