package apphost

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAgentCannotTakeDesktopWindows(t *testing.T) {
	m := NewManager()
	defer m.Close()
	env := m.Register("agent", "agent")
	for _, action := range []Request{
		{Action: "attach", Target: "Discord Canary"},
		{Action: "launch", Path: "DiscordCanary.exe", Mode: "desktop"},
		{Action: "attach", Target: "123", Confirm: true, Mode: "compatibility"},
		{Action: "launch", Path: "DiscordCanary.exe", Mode: "compatibility", Confirm: true},
	} {
		t.Run(action.Action+"/"+action.Target, func(t *testing.T) {
			if _, err := m.Do(t.Context(), "agent", action); err == nil || !strings.Contains(err.Error(), "App Lab") {
				t.Fatalf("desktop takeover was not blocked: %v", err)
			}
			raw, err := json.Marshal(action)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", m.URL+"/action", strings.NewReader(string(raw)))
			req.Header.Set("Authorization", "Bearer "+env["FEATHER_APP_TOKEN"])
			reply := httptest.NewRecorder()
			m.serve(reply, req)
			if reply.Code != http.StatusInternalServerError || !strings.Contains(reply.Body.String(), "App Lab") {
				t.Fatalf("raw agent request escaped policy: %d %s", reply.Code, reply.Body)
			}
		})
	}
	if len(m.Instances()) != 0 {
		t.Fatal("blocked agent request registered a desktop window")
	}
}

func TestMCPDoesNotOfferDesktopTakeover(t *testing.T) {
	m := NewManager()
	defer m.Close()
	env := m.Register("agent", "agent")
	for _, args := range []string{
		`{"action":"attach","target":"Discord Canary"}`,
		`{"action":"launch","path":"DiscordCanary.exe","mode":"compatibility"}`,
		`{"action":"launch","path":"DiscordCanary.exe","mode":"desktop"}`,
	} {
		req := httptest.NewRequest("POST", m.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"app","arguments":`+args+`}}`))
		req.Header.Set("Authorization", "Bearer "+env["FEATHER_APP_TOKEN"])
		req.Header.Set("Content-Type", "application/json")
		reply := httptest.NewRecorder()
		m.serve(reply, req)
		var response struct {
			Error  json.RawMessage `json:"error"`
			Result struct {
				IsError bool `json:"isError"`
			} `json:"result"`
		}
		if err := json.Unmarshal(reply.Body.Bytes(), &response); err != nil {
			t.Fatal(err, reply.Body.String())
		}
		if len(response.Error) == 0 && !response.Result.IsError {
			t.Fatalf("MCP desktop takeover accepted: %s", reply.Body)
		}
	}
	if len(m.Instances()) != 0 {
		t.Fatal("MCP registered a desktop window")
	}
}
