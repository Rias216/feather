package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/control"
)

var codexModelCache sync.Map

type cachedCodexModel struct {
	info  os.FileInfo
	model string
}

type controlContextKey struct{}

// WithControl connects only this interpretation to its owning Feather window.
func WithControl(ctx context.Context, env map[string]string) context.Context {
	return context.WithValue(ctx, controlContextKey{}, env)
}

func controllerInstructions(harness string) []string {
	if harness == "codex" {
		return []string{"--config", "developer_instructions=" + strconv.Quote(Instructions)}
	}
	if harness == "claude" {
		return []string{"--system-prompt", Instructions}
	}
	return nil
}

func controllerMCPOptions(harness, helper string) []string {
	if harness == "codex" {
		return []string{"--config", "mcp_servers.feather.command=" + strconv.Quote(helper), "--config", `mcp_servers.feather.args=["mcp"]`, "--config", `mcp_servers.feather.env_vars=["FEATHER_CONTROL_URL","FEATHER_CONTROL_TOKEN"]`, "--config", `mcp_servers.feather.required=true`, "--config", `mcp_servers.feather.default_tools_approval_mode="approve"`}
	}
	if harness == "claude" {
		data, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"feather": map[string]any{"command": helper, "args": []string{"mcp"}}}})
		return []string{"--mcp-config", string(data), "--allowedTools", "mcp__feather__*"}
	}
	return nil
}

// Controller resolves an installed agent harness. There is deliberately no
// keyword-parser fallback: natural speech is interpreted by the chosen model.
func Controller(cfg config.Voice) (harness, executable, model string, err error) {
	harness, model = cfg.HarnessName(), cfg.Model
	if harness == "custom" {
		if len(cfg.Controller) == 0 {
			err = fmt.Errorf("choose a controller harness in Settings > Voice controller")
			return
		}
		return harness, cfg.Controller[0], model, nil
	}
	if harness == "auto" {
		harness = "opencode"
	}
	var ok bool
	executable, ok = config.Which(harness)
	if !ok {
		return harness, "", model, fmt.Errorf("install %s or select an installed harness in Settings > Voice controller", harness)
	}
	if harness == "opencode" && model == "" {
		model = DefaultOpenCodeModel
	}
	if model == "" && harness == "codex" {
		root := os.Getenv("CODEX_HOME")
		if root == "" {
			if home, e := os.UserHomeDir(); e == nil {
				root = filepath.Join(home, ".codex")
			}
		}
		path := filepath.Join(root, "config.toml")
		if info, e := os.Stat(path); e == nil {
			if saved, ok := codexModelCache.Load(path); ok {
				cached := saved.(cachedCodexModel)
				if cached.info.ModTime().Equal(info.ModTime()) && cached.info.Size() == info.Size() {
					return harness, executable, cached.model, nil
				}
			}
			var saved struct {
				Model string `toml:"model"`
			}
			if _, e := toml.DecodeFile(path, &saved); e == nil {
				model = saved.Model
				codexModelCache.Store(path, cachedCodexModel{info: info, model: model})
			}
		} else {
			codexModelCache.Delete(path)
		}
	}
	return
}

var actionKinds = []string{"session_select", "session_new", "session_rename", "session_close", "focus", "launch", "prompt", "dictate", "key", "mark", "mark_all", "close", "restart", "zoom", "rotate", "balance", "split", "layout", "sidebar", "directory", "browser", "scroll", "help", "palette", "quit"}

func planSchema() []byte {
	data, _ := json.Marshal(map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"actions", "message"},
		"properties": map[string]any{"message": map[string]any{"type": []string{"string", "null"}}, "actions": map[string]any{
			"type": "array", "maxItems": 16,
			"items": map[string]any{"type": "object", "additionalProperties": false,
				"required": []string{"kind", "session", "pane", "text", "value"},
				"properties": map[string]any{
					"kind":    map[string]any{"type": "string", "enum": actionKinds},
					"session": map[string]any{"type": []string{"integer", "null"}},
					"pane":    map[string]any{"type": []string{"integer", "null"}},
					"text":    map[string]any{"type": []string{"string", "null"}},
					"value":   map[string]any{"type": []string{"string", "null"}},
				},
			},
		}},
	})
	return data
}

func interpretHarness(ctx context.Context, cfg config.Voice, prompt string) (Plan, error) {
	if err := cfg.Validate(); err != nil {
		return Plan{}, err
	}
	harness, executable, model, err := Controller(cfg)
	if err != nil {
		return Plan{}, err
	}
	argv := []string(cfg.Controller)
	connection, _ := ctx.Value(controlContextKey{}).(map[string]string)
	helper, _ := os.Executable()
	if supplied := connection["FEATHER_CONTROL_HELPER"]; supplied != "" {
		helper = supplied
	}
	var temporary, answer string
	if harness != "custom" {
		temporary, err = os.MkdirTemp("", "feather-voice-controller-")
		if err != nil {
			return Plan{}, err
		}
		defer os.RemoveAll(temporary)
		if harness == "codex" {
			schema := filepath.Join(temporary, "actions.schema.json")
			answer = filepath.Join(temporary, "answer.json")
			if err = os.WriteFile(schema, planSchema(), 0o600); err != nil {
				return Plan{}, err
			}
			argv = []string{executable, "exec", "--ephemeral", "--skip-git-repo-check", "--ignore-user-config", "--sandbox", "read-only", "--disable", "shell_tool", "--color", "never", "--output-schema", schema, "--output-last-message", answer}
		} else if harness == "opencode" {
			if err := writeOpenCodeConfig(temporary, connection); err != nil {
				return Plan{}, err
			}
			if err := prepareOpenCodeAgent(ctx, executable, temporary); err != nil {
				return Plan{}, err
			}
			argv = []string{executable, "run", "--standalone", "--format", "json", "--agent", openCodeAgentID()}
		} else {
			argv = []string{executable, "--print", "--output-format", "json", "--json-schema", string(planSchema()), "--tools", "", "--no-session-persistence", "--strict-mcp-config"}
			if len(connection) == 0 {
				argv = append(argv, "--mcp-config", `{"mcpServers":{}}`)
			}
		}
		argv = append(argv, controllerModelOptions(harness, model, cfg.Reasoning)...)
		argv = append(argv, controllerInstructions(harness)...)
		if len(connection) > 0 {
			argv = append(argv, controllerMCPOptions(harness, helper)...)
		}
		if harness == "codex" {
			argv = append(argv, "-")
		}
	}
	cmd, err := commandWithReasoning(ctx, argv, model, cfg.Language, cfg.Reasoning, prompt)
	if err != nil {
		return Plan{}, err
	}
	if len(connection) > 0 {
		cmd.Env = control.CommandEnv(cmd.Env, connection)
	}
	if harness == "claude" && cfg.Reasoning != "" {
		// Claude gives this environment variable precedence over --effort.
		// An inherited value must not override the user's Feather selection.
		cmd.Env = append(cmd.Env, "CLAUDE_CODE_EFFORT_LEVEL="+cfg.Reasoning)
	}
	if temporary != "" {
		cmd.Dir = temporary
	}
	var out, stderr cappedBuffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Plan{}, ctx.Err()
		}
		detail := strings.TrimSpace(stderr.String())
		if harness == "claude" {
			if failure, e := claudeResult(out.Bytes()); e == nil && failure.Result != "" {
				detail = failure.Result
			}
		}
		if harness == "opencode" {
			if _, e := openCodeResult(out.Bytes()); e != nil {
				detail = e.Error()
			}
		}
		return Plan{}, fmt.Errorf("%s controller failed: %w: %s", harness, err, detail)
	}
	if answer != "" {
		f, e := os.Open(answer)
		if e != nil {
			return Plan{}, fmt.Errorf("Codex returned no action plan: %w", e)
		}
		defer f.Close()
		data, e := io.ReadAll(io.LimitReader(f, outputLimit+1))
		if e != nil || len(data) > outputLimit {
			return Plan{}, fmt.Errorf("could not read a bounded Codex action plan")
		}
		return Decode(data)
	}
	if harness == "claude" {
		result, err := claudeResult(out.Bytes())
		if err != nil {
			return Plan{}, fmt.Errorf("Claude returned invalid JSON: %w", err)
		}
		if result.IsError {
			return Plan{}, fmt.Errorf("Claude controller: %s", result.Result)
		}
		if len(result.Structured) > 0 {
			return Decode(result.Structured)
		}
		return Decode([]byte(result.Result))
	}
	if harness == "opencode" {
		return openCodeResult(out.Bytes())
	}
	return Decode(out.Bytes())
}

func controllerModelOptions(harness, model, reasoning string) []string {
	var args []string
	if harness == "opencode" && reasoning != "" {
		model, _, _ = strings.Cut(model, "#")
		model += "#" + reasoning
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if reasoning != "" {
		switch harness {
		case "codex":
			args = append(args, "--config", "model_reasoning_effort="+strconv.Quote(reasoning))
		case "claude":
			args = append(args, "--effort", reasoning)
		}
	}
	return args
}

type claudeResponse struct {
	Type       string          `json:"type"`
	Structured json.RawMessage `json:"structured_output"`
	Result     string          `json:"result"`
	IsError    bool            `json:"is_error"`
}

func claudeResult(data []byte) (claudeResponse, error) {
	var result claudeResponse
	if strings.HasPrefix(strings.TrimSpace(string(data)), "[") {
		var events []claudeResponse
		if err := json.Unmarshal(data, &events); err != nil {
			return result, err
		}
		for _, event := range events {
			if event.Type == "result" {
				result = event
			}
		}
		if result.Type == "" {
			return result, fmt.Errorf("Claude returned no result event")
		}
		return result, nil
	}
	err := json.Unmarshal(data, &result)
	return result, err
}
