package voice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/control"
)

func TestCodexDefaultModelTracksConfigChanges(t *testing.T) {
	directory := t.TempDir()
	executable := "codex"
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	if err := os.WriteFile(filepath.Join(directory, executable), []byte("test executable"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", directory)
	t.Setenv("CODEX_HOME", directory)
	path := filepath.Join(directory, "config.toml")
	check := func(want string) {
		t.Helper()
		harness, _, model, err := Controller(config.Voice{Harness: "codex"})
		if err != nil || harness != "codex" || model != want {
			t.Fatalf("default model=%q, want %q: %v", model, want, err)
		}
	}
	check("") // Opening settings before first-time CLI setup must not pin an empty default.
	for i, name := range []string{"first", "other"} {
		if err := os.WriteFile(path, []byte("model = "+`"`+name+`"`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		modified := time.Unix(1_700_000_000+int64(i), 0)
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
		check(name)
	}
	_, _, model, err := Controller(config.Voice{Harness: "codex", Model: "explicit"})
	if err != nil || model != "explicit" {
		t.Fatalf("explicit model was overridden: %q %v", model, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestControllerModelAndReasoningOptions(t *testing.T) {
	for _, tt := range []struct {
		harness, model, reasoning string
		want                      []string
	}{
		{"opencode", "provider/model", "high", []string{"--model", "provider/model#high"}},
		{"opencode", "provider/model#low", "high", []string{"--model", "provider/model#high"}},
		{"opencode", "provider/model#thinking", "", []string{"--model", "provider/model#thinking"}},
		{"codex", "selected-codex", "xhigh", []string{"--model", "selected-codex", "--config", `model_reasoning_effort="xhigh"`}},
		{"claude", "sonnet", "high", []string{"--model", "sonnet", "--effort", "high"}},
		{"claude", "", "max", []string{"--effort", "max"}},
		{"codex", "chosen", "", []string{"--model", "chosen"}},
		{"codex", "", "", nil},
	} {
		if got := controllerModelOptions(tt.harness, tt.model, tt.reasoning); !slices.Equal(got, tt.want) {
			t.Errorf("%s %s %s: got %v; want %v", tt.harness, tt.model, tt.reasoning, got, tt.want)
		}
	}
}

func TestNativeHarnessInstructionsAndMCPKeepTheSelectedModel(t *testing.T) {
	for _, harness := range []string{"codex", "claude"} {
		instructions := controllerInstructions(harness)
		if !strings.Contains(strings.Join(instructions, " "), "dedicated workspace controller") {
			t.Fatalf("%s lacks native instructions", harness)
		}
		mcp := strings.Join(controllerMCPOptions(harness, `C:\Feather App\feather.exe`), " ")
		if !strings.Contains(mcp, "feather") || strings.Contains(mcp, "opencode") || strings.Contains(mcp, "--model") {
			t.Fatalf("MCP changed controller routing: %s", mcp)
		}
		if harness == "codex" && !strings.Contains(mcp, "FEATHER_CONTROL_TOKEN") {
			t.Fatal("Codex MCP child does not inherit the request-scoped connection")
		}
	}
	got := controllerModelOptions("codex", "gpt-6.1-terra", "high")
	if !slices.Contains(got, "gpt-6.1-terra") || slices.Contains(got, DefaultOpenCodeModel) {
		t.Fatalf("Codex Terra selection was rerouted: %v", got)
	}
}

func TestInstalledCodexFeatherMCP(t *testing.T) {
	helper := os.Getenv("FEATHER_TEST_MCP_HELPER")
	if helper == "" {
		t.Skip("set FEATHER_TEST_MCP_HELPER to a built feather executable to test Codex tool use")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var focused atomic.Bool
	tools := []control.Tool{
		{Name: "feather_state", Description: "Read current Feather workspace", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}},
		{Name: "feather_actions", Description: "Execute Feather workspace actions. Do not repeat these actions in the final response.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"actions": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{"kind": map[string]string{"type": "string"}, "pane": map[string]string{"type": "integer"}}, "required": []string{"kind", "pane"}, "additionalProperties": false}}}, "required": []string{"actions"}, "additionalProperties": false}},
	}
	server, err := control.Start(ctx, control.Catalog{Tools: tools, Instructions: Instructions}, func(_ context.Context, name string, args json.RawMessage) (any, error) {
		if name == "feather_state" {
			return workspace(), nil
		}
		plan, err := Decode(args)
		if err != nil {
			return nil, err
		}
		if err := Validate(plan, workspace()); err != nil {
			return nil, err
		}
		if len(plan.Actions) == 1 && plan.Actions[0].Kind == "focus" && plan.Actions[0].Pane == 25 {
			focused.Store(true)
		}
		return map[string]any{"ok": true, "focused": 25}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	connection := server.Env()
	connection["FEATHER_CONTROL_HELPER"] = helper
	model := os.Getenv("FEATHER_TEST_CONTROLLER_MODEL")
	if model == "" {
		model = "gpt-6.1-terra"
	}
	plan, err := Interpret(WithControl(ctx, connection), config.Voice{Harness: "codex", Model: model, Reasoning: "low"}, "Use feather_state and feather_actions to select terminal two in this simulated workspace. Perform the selection through the tool, then return an empty final action plan.", workspace())
	if err != nil || !focused.Load() || len(plan.Actions) != 0 {
		t.Fatalf("Codex %s did not use Feather MCP: focus=%v plan=%+v err=%v", model, focused.Load(), plan, err)
	}
	t.Logf("Codex %s used Feather MCP and returned no duplicate actions", model)
}

func TestInstalledVoiceHarness(t *testing.T) {
	harness := os.Getenv("FEATHER_TEST_CONTROLLER")
	if harness == "" {
		t.Skip("set FEATHER_TEST_CONTROLLER=opencode, codex or claude for a live harness smoke test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	plan, err := Interpret(ctx, config.Voice{Harness: harness, Model: os.Getenv("FEATHER_TEST_CONTROLLER_MODEL")}, "Please switch me over to the second terminal", workspace())
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(plan, workspace()); err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 1 || plan.Actions[0].Kind != "focus" || plan.Actions[0].Pane != 25 {
		t.Fatalf("incorrect plan: %+v", plan)
	}
	t.Logf("%s returned a validated natural-language action plan: %+v", harness, plan)
	plan, err = Interpret(ctx, config.Voice{Harness: harness, Model: os.Getenv("FEATHER_TEST_CONTROLLER_MODEL")}, "Make a new session named Peanut, launch Codex there, and ask it to inspect the Qdrant integration.", workspace())
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(plan, workspace()); err != nil {
		t.Fatal(err)
	}
	if len(plan.Actions) != 3 || plan.Actions[0].Kind != "session_new" || plan.Actions[0].Text != "Peanut" || plan.Actions[1].Kind != "launch" || plan.Actions[1].Value != "codex" || plan.Actions[2].Kind != "prompt" || !strings.Contains(plan.Actions[2].Text, "Qdrant") {
		t.Fatalf("incorrect composed plan: %+v", plan)
	}
	t.Logf("%s resolved agent names and a new session in a composed plan: %+v", harness, plan)
}

func TestClaudeResultEnvelopesAndAuthErrors(t *testing.T) {
	for _, data := range []string{`{"type":"result","structured_output":{"actions":[{"kind":"focus","pane":25}]}}`, `[{"type":"system"},{"type":"result","structured_output":{"actions":[{"kind":"focus","pane":25}]}}]`} {
		result, err := claudeResult([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		plan, err := Decode(result.Structured)
		if err != nil || plan.Actions[0].Pane != 25 {
			t.Fatalf("bad Claude plan: %+v %v", plan, err)
		}
	}
	result, err := claudeResult([]byte(`[{"type":"result","is_error":true,"result":"OAuth session expired"}]`))
	if err != nil || !result.IsError || result.Result != "OAuth session expired" {
		t.Fatal("lost authentication error")
	}
}
