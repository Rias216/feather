package apphost

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMCPValidatesWholePacketBeforeInput(t *testing.T) {
	calls := 0
	server := appMCP(func(context.Context, Request) (any, error) { calls++; return nil, nil })
	for _, test := range []struct{ tool, args string }{
		{"app_launch", `{}`}, {"app_launch", `{"path":""}`},
		{"app_launch", `{"path":"x","owner":"another-agent"}`},
		{"app_launch", `{"path":"x","timeoutMs":0}`},
		{"app_launch", `{"path":"x","timeoutMs":60001}`},
		{"app_diagnostics", `{"app":"a1","owner":"another-agent"}`},
		{"app_action", `{"action":"fill","text":"missing target"}`},
		{"app_action", `{"action":"invoke"}`},
		{"app_action", `{"action":"exec","text":"shell injection"}`},
		{"app_flow", `{"steps":[{"action":"fill","target":"id:101","text":"must not write"},{"action":"exec","text":"bad"}]}`},
		{"app_flow", `{"steps":[{"action":"read","target":"id:101","app":"another-app"}]}`},
		{"app_action", `{"action":"resize","width":1,"height":100}`},
		{"app_screenshot", `{"maxWidth":3000}`},
		{"app_close", `{"mode":"force-close"}`},
	} {
		result, err := server.Call(t.Context(), test.tool, json.RawMessage(test.args))
		if err == nil {
			t.Fatalf("accepted %s %s: %+v", test.tool, test.args, result)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid packets reached apps: %d", calls)
	}
}

func TestMCPRejectsInvalidTypedArgumentsBeforeAnyAction(t *testing.T) {
	for _, raw := range []string{
		`{"action":"fill","target":"id:101","text":null}`,
		`{"action":"fill","target":"id:101","observe":null}`,
		`{"action":"launch","path":"fixture.exe","mode":"compat"}`,
		`{"action":"launch","path":"fixture.exe","args":[null]}`,
		`{"action":"launch","path":"fixture.exe","args":null}`,
		`{"action":"close","mode":"force-close"}`,
		`{"action":"cancel-close","mode":null}`,
		`{"action":"snapshot","maxElements":0}`,
		`{"action":"snapshot","maxElements":null}`,
		`{"action":"screenshot","maxWidth":0}`,
		`{"action":"click","coordinates":true,"x":null,"y":0}`,
		`{"action":"click","coordinates":true,"button":"invalid"}`,
		`{"action":"click","coordinates":true,"clicks":3}`,
		`{"action":"scroll","delta":101}`,
		`{"action":"scroll","wheelDelta":-12001}`,
		`{"action":"read","target":"id:101","timeoutMs":0}`,
		`{"action":"read","target":"id:101","window":0}`,
		`{"action":"flow","steps":[{"action":"fill","target":"id:101","text":"must not write"},{"action":"click","coordinates":true,"button":"invalid"}]}`,
		`{"action":"flow","steps":[{"action":"fill","target":"id:101","text":"must not write"},{"action":"read","target":"id:101","app":"another-app"}]}`,
		`{"action":"flow","steps":[{"action":"stroke","points":[[null,0],[1,1]]}]}`,
	} {
		t.Run(raw, func(t *testing.T) {
			calls := 0
			server := appMCP(func(context.Context, Request) (any, error) {
				calls++
				return map[string]any{"app": "a1", "status": "complete"}, nil
			})
			_, err := server.Call(t.Context(), "app", json.RawMessage(raw))
			if err == nil || calls != 0 {
				t.Fatalf("invalid arguments reached the app: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestMCPTypedArgumentBoundariesAndEmptyValues(t *testing.T) {
	for _, raw := range []string{
		`{"action":"fill","target":"id:101","text":"","observe":false}`,
		`{"action":"launch","path":"fixture.exe","args":[],"timeoutMs":1}`,
		`{"action":"snapshot","maxElements":1}`,
		`{"action":"snapshot","maxElements":2000}`,
		`{"action":"click","coordinates":true,"x":0,"y":0,"clicks":2,"button":"middle"}`,
		`{"action":"scroll","delta":-100,"wheelDelta":12000}`,
		`{"action":"resize","width":64,"height":4096}`,
		`{"action":"flow","steps":[{"action":"expect","target":"id:101","text":"","timeoutMs":10000}]}`,
	} {
		t.Run(raw, func(t *testing.T) {
			name, args, err := appOperation(json.RawMessage(raw))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := appToolRequest(name, args); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func BenchmarkMCPFlowPreflight(b *testing.B) {
	raw := json.RawMessage(`{"action":"flow","app":"a1","observe":false,"steps":[{"action":"fill","target":"id:101","text":"Zażółć 世界"},{"action":"expect","target":"id:102","property":"enabled","text":"true","timeoutMs":10000},{"action":"invoke","target":"id:102"},{"action":"expect","target":"id:104","text":"Applied"}]}`)
	b.ReportAllocs()
	for b.Loop() {
		name, args, err := appOperation(raw)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := appToolRequest(name, args); err != nil {
			b.Fatal(err)
		}
	}
}

func TestMCPDefaultsAndStoppedFlowEvidence(t *testing.T) {
	deadline, err := appToolRequest("app_launch", json.RawMessage(`{"path":"example.exe","timeoutMs":60000}`))
	if err != nil || deadline.TimeoutMs != 60000 {
		t.Fatal("launch deadline was not preserved", deadline, err)
	}
	diagnostics, err := appToolRequest("app_diagnostics", json.RawMessage(`{"app":"a1"}`))
	if err != nil || diagnostics.Action != "diagnostics" || diagnostics.App != "a1" {
		t.Fatal("diagnostics did not stay scoped", diagnostics, err)
	}
	launch, err := appToolRequest("app_launch", json.RawMessage(`{"path":"example.exe","args":["--example=a b"]}`))
	if err != nil || !launch.Observe || !launch.Overview || launch.Args[0] != "--example=a b" {
		t.Fatal(launch, err)
	}
	snapshot, err := appToolRequest("app_snapshot", json.RawMessage(`{}`))
	if err != nil || snapshot.Overview {
		t.Fatal(snapshot, err)
	}
	result, err := appToolResult("app_flow", map[string]any{"status": "stopped", "completed": 1, "steps": []any{map[string]any{"error": "target changed", "outcome": "unknown; inspect before retrying"}}, "observation": map[string]any{"app": "a1", "text": "Button \"Retry\"\nText \"Saved\"\n"}})
	if err != nil || !result.IsError || !strings.Contains(result.Content[0].Text, "Controls:\nButton") || result.StructuredContent["completed"] != float64(1) {
		t.Fatal(result, err)
	}
}

func TestMCPOwnerAuthenticationAndOrigin(t *testing.T) {
	m := NewManager()
	defer m.Close()
	env := m.Register("mcp-auth", "test")
	for _, test := range []struct {
		origin, host, token string
		status              int
	}{
		{"", "", env["FEATHER_APP_TOKEN"], http.StatusOK},
		{"", "", "wrong", http.StatusUnauthorized},
		{"https://example.com", "", env["FEATHER_APP_TOKEN"], http.StatusForbidden},
		{"", "example.com", env["FEATHER_APP_TOKEN"], http.StatusForbidden},
	} {
		req := httptest.NewRequest("POST", m.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+test.token)
		req.Header.Set("Origin", test.origin)
		if test.host != "" {
			req.Host = test.host
		}
		reply := httptest.NewRecorder()
		m.serve(reply, req)
		if reply.Code != test.status {
			t.Fatalf("%+v: %d %s", test, reply.Code, reply.Body)
		}
	}
}

func TestMCPAgentSetupPreservesSettingsAndNeverPersistsCredentials(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	previous := `{"otherSetting":{"keep":true},"mcpServers":{"user-server":{"url":"https://example.com/mcp"}}}`
	if err := os.WriteFile(path, []byte(previous), 0600); err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(directory, "feather.exe")
	env := map[string]string{"ANTIGRAVITY_GEMINI_DIR": directory, "FEATHER_APP_HELPER": helper, "FEATHER_APP_URL": "http://127.0.0.1:1234", "FEATHER_APP_TOKEN": "never-persist-this"}
	if _, err := ConfigureAgentMCP([]string{"agy"}, env); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "never-persist-this") || !strings.Contains(string(raw), "user-server") || !strings.Contains(string(raw), "otherSetting") || !strings.Contains(string(raw), "feather_app") {
		t.Fatalf("bad AGY config %s: %v", raw, err)
	}
	if _, err := ConfigureAgentMCP([]string{"agy"}, env); err != nil {
		t.Fatal(err)
	}
	again, _ := os.ReadFile(path)
	if string(raw) != string(again) {
		t.Fatal("repeated setup rewrote AGY config")
	}
	env["OPENCODE_CONFIG_CONTENT"] = `{"model":"user/provider","mcp":{"other":{"enabled":false}},"permissions":[{"action":"*","effect":"deny"}]}`
	argv, err := ConfigureAgentMCP([]string{"opencode", "run", "--model", "user/provider"}, env)
	if err != nil || argv[len(argv)-1] != "--standalone" {
		t.Fatal(argv, err)
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(env["OPENCODE_CONFIG_CONTENT"]), &settings); err != nil {
		t.Fatal(err)
	}
	if settings["model"] != "user/provider" || settings["permissions"] == nil || settings["mcp"].(map[string]any)["other"] == nil {
		t.Fatal("OpenCode settings lost")
	}
	argv, err = ConfigureAgentMCP(argv, env)
	if err != nil || strings.Count(strings.Join(argv, " "), "--standalone") != 1 {
		t.Fatal(argv, err)
	}
	remote := []string{"opencode", "--server", "http://localhost:9999"}
	got, err := ConfigureAgentMCP(remote, env)
	if err != nil || !reflect.DeepEqual(got, remote) {
		t.Fatal(got, err)
	}
}

func TestMCPCompactSelectorsUseTheFullTree(t *testing.T) {
	visible := UIElement{ID: "duplicate", Type: "Button", Name: "Same", Ref: "ref:worker:1", Enabled: true}
	hidden := visible
	hidden.Ref, hidden.Offscreen = "ref:worker:2", true
	text := compactSnapshotText([]UIElement{visible}, []UIElement{visible, hidden})
	if !strings.Contains(text, `target="ref:worker:1"`) || strings.Contains(text, `target="id:duplicate"`) {
		t.Fatal(text)
	}
}

func TestMCPAgentSetupPreservesCanonicalOpenCodeServersAndManagement(t *testing.T) {
	env := map[string]string{"FEATHER_APP_HELPER": "feather.exe", "OPENCODE_CONFIG_CONTENT": `{"mcp":{"servers":{"user":{"disabled":true}}}}`}
	if _, err := ConfigureAgentMCP([]string{"opencode"}, env); err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err := json.Unmarshal([]byte(env["OPENCODE_CONFIG_CONTENT"]), &config); err != nil {
		t.Fatal(err)
	}
	servers := config["mcp"].(map[string]any)["servers"].(map[string]any)
	if servers["user"] == nil || servers["feather_app"] == nil {
		t.Fatal("canonical servers lost")
	}
	for _, command := range []string{"models", "auth", "mcp", "serve", "debug"} {
		argv := []string{"opencode", command}
		before := env["OPENCODE_CONFIG_CONTENT"]
		got, err := ConfigureAgentMCP(argv, env)
		if err != nil || !reflect.DeepEqual(got, argv) || env["OPENCODE_CONFIG_CONTENT"] != before {
			t.Fatal("management command changed", command, got, err)
		}
	}
}
