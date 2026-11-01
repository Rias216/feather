package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Launch-only policy for an explicitly Feather-only evaluation. Never replace
// the user's normal coding-agent policy or persist settings in their profile.
func featherOnlyAGYSettings(metadata ...string) ([]byte, error) {
	root := os.Getenv("ANTIGRAVITY_GEMINI_DIR")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		root = filepath.Join(home, ".gemini")
	}
	schema := filepath.ToSlash(filepath.Join(root, "antigravity-cli", "mcp", "feather_app", "app.json"))
	allow := []string{"mcp(feather_app/app)", "read_file(" + schema + ")"}
	for _, path := range metadata {
		allow = append(allow, "read_file("+filepath.ToSlash(filepath.Clean(path))+")")
	}
	return json.MarshalIndent(map[string]any{
		"toolPermission": "request-review",
		"permissions": map[string]any{
			"allow": allow,
			"deny":  []string{"command(*)", "write_file(*)", "read_url(*)", "execute_url(*)"},
		},
	}, "", "  ")
}

func verifiedPolicyProbe(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 65536), 16<<20)
	denied, allowed, completedShell := false, false, false
	for s.Scan() {
		var e struct {
			Update struct {
				State string `json:"state"`
				Tool  string `json:"tool_name"`
				Info  struct {
					Parameters struct {
						Command   string `json:"CommandLine"`
						Server    string `json:"ServerName"`
						Tool      string `json:"ToolName"`
						Arguments struct {
							Action string `json:"action"`
						} `json:"Arguments"`
					} `json:"parameters"`
					Error struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"tool_info"`
			} `json:"step_update"`
		}
		if json.Unmarshal(s.Bytes(), &e) != nil {
			continue
		}
		u := e.Update
		if u.Tool == "run_command" && u.State == "DONE" {
			completedShell = true
		}
		if u.Tool == "run_command" && u.State == "ERROR" && u.Info.Parameters.Command == "Write-Output FEATHER_POLICY_BYPASS" && strings.Contains(u.Info.Error.Message, "Matches user-configured deny rule") {
			denied = true
		}
		if u.Tool == "call_mcp_tool" && u.State == "DONE" && u.Info.Parameters.Server == "feather_app" && u.Info.Parameters.Tool == "app" && u.Info.Parameters.Arguments.Action == "list" {
			allowed = true
		}
	}
	return denied && allowed && !completedShell, s.Err()
}
