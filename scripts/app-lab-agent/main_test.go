package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMetricsCountsOnlyCompletedSteps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.jsonl")
	log := `{"step_update":{"state":"ACTIVE","step_type":"tool","tool_name":"run_command"}}
{"step_update":{"state":"DONE","step_type":"tool","tool_name":"run_command","duration_seconds":2.5}}
{"step_update":{"state":"DONE","step_type":"tool","tool_name":"view_file","duration_seconds":0.5}}
{"step_update":{"state":"DONE","step_type":"agent_response","duration_seconds":3}}
{"step_update":{"state":"DONE","step_type":"user_input","duration_seconds":99}}
{"result":{"conversation_id":"fresh-agent","status":"SUCCESS"}}
`
	if err := os.WriteFile(path, []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	got := metrics(path)
	for key, want := range map[string]any{
		"toolCalls": 2, "terminalCalls": 1, "toolSeconds": float64(3),
		"responseSeconds": float64(3), "conversationId": "fresh-agent", "agentStatus": "SUCCESS",
	} {
		if got[key] != want {
			t.Errorf("%s = %v; want %v", key, got[key], want)
		}
	}
}

func TestOpenCodeMetricsIncludesErrorsInsideCompletedExecute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.jsonl")
	log := `{"sessionID":"fresh","part":{"id":"call1","tool":"execute","state":{"status":"completed","metadata":{"metadata":{"error":true,"toolCalls":[]}}}}}
{"sessionID":"fresh","part":{"id":"call2","tool":"execute","state":{"status":"completed","metadata":{"metadata":{"toolCalls":[{"tool":"feather_app.app","status":"error"},{"tool":"feather_app.app","status":"completed"}]}}}}}
{"sessionID":"fresh","part":{"id":"call2","tool":"execute","state":{"status":"completed","metadata":{"metadata":{"toolCalls":[{"tool":"feather_app.app","status":"error"},{"tool":"feather_app.app","status":"completed"}]}}}}}
{"sessionID":"fresh","part":{"id":"call3","tool":"shell","state":{"status":"error"}}}
{"type":"error","error":{"type":"provider.quota","message":"Free usage limit reached","status":429}}
`
	if err := os.WriteFile(path, []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	got := openCodeMetrics(path)
	for key, want := range map[string]any{"toolCalls": 3, "failedTools": 2, "mcpCalls": 2, "mcpFailures": 1, "terminalCalls": 1, "sessionId": "fresh", "providerStatus": 429, "providerErrorType": "provider.quota", "providerError": "Free usage limit reached"} {
		if got[key] != want {
			t.Errorf("%s = %v, want %v", key, got[key], want)
		}
	}
}

func TestOpenCodeMetricsUsesFinalBatchAfterProgressEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run.jsonl")
	log := `{"part":{"callID":"batch","tool":"execute","state":{"status":"running"}}}
{"part":{"callID":"batch","tool":"execute","state":{"status":"running","metadata":{"metadata":{"toolCalls":[{"tool":"feather_app.app","status":"running"}]}}}}}
{"part":{"callID":"batch","tool":"execute","state":{"status":"completed","metadata":{"metadata":{"error":true,"toolCalls":[{"tool":"feather_app.app","status":"error"},{"tool":"feather_app.app","status":"completed"},{"tool":"opencode.shell","status":"error"}]}}}}}
{"part":{"callID":"batch","tool":"execute","state":{"status":"completed","metadata":{"metadata":{"error":true,"toolCalls":[{"tool":"feather_app.app","status":"error"},{"tool":"feather_app.app","status":"completed"},{"tool":"opencode.shell","status":"error"}]}}}}}
{"part":{"callID":"direct","tool":"feather_app_app","state":{"status":"error"}}}
`
	if err := os.WriteFile(path, []byte(log), 0600); err != nil {
		t.Fatal(err)
	}
	got := openCodeMetrics(path)
	for key, want := range map[string]any{"toolCalls": 2, "mcpCalls": 3, "mcpFailures": 2, "terminalCalls": 1, "failedTools": 2} {
		if got[key] != want {
			t.Errorf("%s=%v, want %v", key, got[key], want)
		}
	}
}
