//go:build windows

package apphost

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivateMCPNativeWorkflow(t *testing.T) {
	fixture := os.Getenv("FEATHER_LAB_FIXTURE")
	if fixture == "" {
		t.Skip("requires App Lab fixture")
	}
	m := NewManager()
	defer m.Close()
	first := m.Register("mcp-first", "MCP first agent")
	second := m.Register("mcp-second", "MCP second agent")
	call := func(env map[string]string, args map[string]any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "app", "arguments": args}})
		req, err := http.NewRequestWithContext(t.Context(), "POST", m.URL+"/mcp", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+env["FEATHER_APP_TOKEN"])
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("MCP HTTP %d: %s", response.StatusCode, body)
		}
		var reply map[string]any
		if err := json.Unmarshal(body, &reply); err != nil || reply["error"] != nil {
			t.Fatalf("RPC failed %s: %v", body, err)
		}
		return reply["result"].(map[string]any)
	}
	launch := call(first, map[string]any{"action": "launch", "path": fixture, "args": []string{"--delayed-enable"}})
	if launch["isError"] == true {
		t.Fatal(launch)
	}
	state := launch["structuredContent"].(map[string]any)
	instance := state["instance"].(map[string]any)
	app := instance["id"].(string)
	if instance["mode"] != "isolated" || instance["owner"] != nil {
		t.Fatal(instance)
	}
	if instance["dataDir"] == "" || instance["isolation"].(map[string]any)["boundary"] != "private-desktop" {
		t.Fatal("MCP did not expose actual desktop boundary", instance)
	}
	inputPath := filepath.Join(t.TempDir(), "input.txt")
	if err := os.WriteFile(inputPath, []byte("explicit MCP exchange"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, request := range []map[string]any{{"action": "import", "app": app, "path": inputPath, "destination": "input.txt"}, {"action": "files", "app": app}, {"action": "export", "app": app, "path": "input.txt", "destination": filepath.Join(t.TempDir(), "export.txt")}} {
		result := call(first, request)
		if result["isError"] == true {
			t.Fatal(result)
		}
		if request["action"] == "import" || request["action"] == "export" {
			content := result["structuredContent"].(map[string]any)
			if content["sha256"] != fmt.Sprintf("%x", sha256.Sum256([]byte("explicit MCP exchange"))) || content["bytes"] != float64(len("explicit MCP exchange")) {
				t.Fatal("incorrect transfer receipt", content)
			}
		}
		if request["action"] == "export" {
			if raw, err := os.ReadFile(request["destination"].(string)); err != nil || string(raw) != "explicit MCP exchange" {
				t.Fatal("wrong MCP export", err)
			}
		}
	}
	observation, ok := state["observation"].(map[string]any)
	if !ok {
		t.Fatalf("launch did not return startup controls: %+v", state)
	}
	controls, _ := observation["text"].(string)
	if !strings.Contains(controls, `target="id:101" value=""`) || strings.Contains(controls, "bounds=") {
		t.Fatal(controls)
	}
	denied := call(second, map[string]any{"action": "read", "app": app, "target": "id:101"})
	if denied["isError"] != true {
		t.Fatalf("cross-owner access succeeded: %+v", denied)
	}
	const text = "MCP native — Zażółć 世界"
	flow := call(first, map[string]any{"action": "flow", "app": app, "observe": false, "steps": []map[string]any{
		{"action": "fill", "target": "id:101", "text": text},
		{"action": "expect", "target": "role:Button:Apply", "property": "enabled", "text": "true", "timeoutMs": 10000},
		{"action": "invoke", "target": "role:Button:Apply"},
		{"action": "expect", "target": "id:104", "text": "Applied 1: " + text, "timeoutMs": 10000},
	}})
	if flow["isError"] == true || flow["structuredContent"].(map[string]any)["completed"] != float64(4) {
		t.Fatal(flow)
	}
	stopped := call(first, map[string]any{"action": "flow", "app": app, "steps": []map[string]any{
		{"action": "expect", "target": "id:104", "text": "never true", "timeoutMs": 50},
		{"action": "fill", "target": "id:101", "text": "must not execute"},
	}})
	stoppedState := stopped["structuredContent"].(map[string]any)
	if stopped["isError"] != true || stoppedState["completed"] != float64(0) || stoppedState["remaining"] != float64(1) || stoppedState["observation"] == nil {
		t.Fatal(stopped)
	}
	read := call(first, map[string]any{"action": "read", "app": app, "target": "id:101"})
	if !strings.Contains(read["content"].([]any)[0].(map[string]any)["text"].(string), text) {
		t.Fatal("guard allowed later mutation", read)
	}
	image := call(first, map[string]any{"action": "screenshot", "app": app, "maxWidth": 640})
	if image["isError"] == true {
		t.Fatal(image)
	}
	content := image["content"].([]any)
	if len(content) != 2 || content[1].(map[string]any)["type"] != "image" || content[1].(map[string]any)["mimeType"] != "image/jpeg" {
		t.Fatal("not an MCP image", image)
	}
	pixels, err := base64.StdEncoding.DecodeString(content[1].(map[string]any)["data"].(string))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(pixels))
	if err != nil || decoded.Bounds().Dx() > 640 {
		t.Fatal("invalid preview image", err)
	}
	if image["structuredContent"].(map[string]any)["nativeWidth"] == nil {
		t.Fatal("native coordinate dimensions missing")
	}
	// The stdio helper uses the exact same owner connection without discovery.
	for key, value := range first {
		if key != "PATH" {
			t.Setenv(key, value)
		}
	}
	var output bytes.Buffer
	if err := MCP(strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"app","arguments":{"action":"list"}}}`+"\n"), &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), app) || strings.Contains(output.String(), "mcp-second") {
		t.Fatal(output.String())
	}
}
