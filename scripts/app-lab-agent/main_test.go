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
