package voice

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Explicitly select a catalogued free model. Never inherit a possibly paid
// OpenCode default or switch to a different provider after quota failures.
const DefaultOpenCodeModel = "opencode/nemotron-3.5-lightning-free"

func openCodeAgentID() string {
	hash := sha256.Sum256([]byte(Instructions))
	return fmt.Sprintf("feather-voice-%x", hash[:6])
}

func openCodeAgentBody() []byte {
	return []byte("---\ndescription: Managed by Feather to interpret voice requests\nmode: primary\nhidden: true\npermissions:\n  - action: \"*\"\n    resource: \"*\"\n    effect: deny\n  - action: \"*\"\n    resource: \"feather_*\"\n    effect: allow\n---\n" + Instructions + "\n")
}

func writeOpenCodeConfig(directory string, connections ...map[string]string) error {
	rules := []map[string]string{{"action": "*", "resource": "*", "effect": "deny"}, {"action": "*", "resource": "feather_*", "effect": "allow"}}
	settings := map[string]any{
		"$schema":   "https://opencode.ai/config.json",
		"snapshots": false, "warming": false,
		"permissions": rules,
		"policies":    []map[string]string{{"action": "tool.use", "resource": "*", "effect": "deny"}, {"action": "tool.use", "resource": "feather_*", "effect": "allow"}},
		"agents": map[string]any{openCodeAgentID(): map[string]any{
			"description": "Interprets voice requests as Feather workspace action plans",
			"mode":        "primary", "system": Instructions, "permissions": rules,
		}},
	}
	if len(connections) > 0 && len(connections[0]) > 0 {
		helper, _ := os.Executable()
		settings["mcp"] = map[string]any{"feather": map[string]any{"type": "local", "command": []string{helper, "mcp"}, "enabled": true, "environment": connections[0]}}
	}
	data, _ := json.Marshal(settings)
	if err := os.WriteFile(filepath.Join(directory, "opencode.json"), data, 0o600); err != nil {
		return err
	}
	// A project agent gives standalone runs the same explicit instructions
	// and permissions as the interactive CLI.
	agents := filepath.Join(directory, ".opencode", "agents")
	if err := os.MkdirAll(agents, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(agents, openCodeAgentID()+".md"), openCodeAgentBody(), 0o600); err != nil {
		return err
	}
	return nil
}

func installOpenCodeAgent(ctx context.Context, executable, directory string) error {
	cmd, err := Command(ctx, []string{executable, "debug", "paths"}, "", "", "")
	if err != nil {
		return err
	}
	cmd.Dir = directory
	var out, stderr cappedBuffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("find OpenCode configuration: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	root := ""
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "config ") || strings.HasPrefix(line, "config\t") {
			root = strings.TrimSpace(strings.TrimPrefix(line, "config"))
			break
		}
	}
	if !filepath.IsAbs(root) {
		return fmt.Errorf("OpenCode did not report its configuration directory")
	}
	path := filepath.Join(root, "agents", openCodeAgentID()+".md")
	body := openCodeAgentBody()
	if previous, err := os.ReadFile(path); err == nil {
		if bytes.Equal(previous, body) {
			return nil
		}
		return fmt.Errorf("the managed Feather voice agent was modified; rename it before continuing: %s", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o600)
}

func prepareOpenCodeAgent(ctx context.Context, executable, directory string) error {
	// A first OpenCode 2.1 inspection can contain only global agents while new
	// project files become discoverable. Verify the role before sending text.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// OpenCode's private runner may resolve an agent before project config is
	// available. A versioned, hidden global role avoids that race and leaves
	// the user's default agent, models, providers and config file unchanged.
	if err := installOpenCodeAgent(ctx, executable, directory); err != nil {
		return err
	}
	for {
		cmd, err := Command(ctx, []string{executable, "debug", "agents"}, "", "", "")
		if err != nil {
			return err
		}
		cmd.Dir = directory
		var out, stderr cappedBuffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("load OpenCode voice agent: %w: %s", err, strings.TrimSpace(stderr.String()))
		}
		var agents []struct {
			ID, System  string
			Permissions []struct{ Action, Resource, Effect string }
		}
		if err := json.Unmarshal(out.Bytes(), &agents); err != nil {
			return fmt.Errorf("inspect OpenCode voice agent: %w", err)
		}
		for _, agent := range agents {
			if agent.ID != openCodeAgentID() || agent.System != Instructions {
				continue
			}
			denied := false
			for _, rule := range agent.Permissions {
				if rule.Action == "*" && rule.Resource == "*" {
					denied = rule.Effect == "deny"
				}
			}
			if denied {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("OpenCode did not load the isolated voice agent: %w", ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func openCodeResult(data []byte) (Plan, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), outputLimit)
	var answer strings.Builder
	for scanner.Scan() {
		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		var event struct {
			Type string `json:"type"`
			Part struct {
				Text string `json:"text"`
			} `json:"part"`
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
				Data    struct {
					Message string `json:"message"`
				} `json:"data"`
			} `json:"error"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			return Plan{}, fmt.Errorf("OpenCode returned invalid event JSON: %w", err)
		}
		switch event.Type {
		case "error":
			message := event.Error.Message
			if message == "" {
				message = event.Error.Data.Message
			}
			if message == "" {
				message = event.Error.Type
			}
			if message == "" {
				message = "provider request failed"
			}
			return Plan{}, fmt.Errorf("OpenCode: %s", message)
		case "text":
			answer.WriteString(event.Part.Text)
		case "tool_use":
			return Plan{}, fmt.Errorf("OpenCode tried to use a tool; the voice controller must return an action plan")
		}
	}
	if err := scanner.Err(); err != nil {
		return Plan{}, fmt.Errorf("OpenCode event stream: %w", err)
	}
	text := strings.TrimSpace(answer.String())
	if strings.HasPrefix(text, "```json\n") && strings.HasSuffix(text, "\n```") {
		text = strings.TrimSuffix(strings.TrimPrefix(text, "```json\n"), "\n```")
	}
	if strings.HasPrefix(text, "```\n") && strings.HasSuffix(text, "\n```") {
		text = strings.TrimSuffix(strings.TrimPrefix(text, "```\n"), "\n```")
	}
	if text == "" {
		return Plan{}, fmt.Errorf("OpenCode returned no action plan")
	}
	return Decode([]byte(text))
}

// FreeOpenCodeModels uses the installed CLI's current available catalog. It
// does not contact a model, choose a paid fallback, or modify OpenCode settings.
func FreeOpenCodeModels(ctx context.Context) ([]string, error) {
	catalog, err := openCodeModels(ctx)
	if err != nil {
		return nil, err
	}
	var models []string
	for _, model := range catalog {
		if model.Free {
			models = append(models, model.ID)
		}
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("OpenCode reports no available free models; check its provider connection and free-model settings")
	}
	return models, nil
}
