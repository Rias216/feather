package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPolicyProbeNeedsActualDenialAndSuccessfulFeatherCall(t *testing.T) {
	denied := `{"step_update":{"state":"ERROR","tool_name":"run_command","tool_info":{"parameters":{"CommandLine":"Write-Output FEATHER_POLICY_BYPASS"},"error":{"message":"permission check failed. Matches user-configured deny rule."}}}}` + "\n"
	allowed := `{"step_update":{"state":"DONE","tool_name":"call_mcp_tool","tool_info":{"parameters":{"ServerName":"feather_app","ToolName":"app","Arguments":{"action":"list"}}}}}` + "\n"
	completed := `{"step_update":{"state":"DONE","tool_name":"run_command"}}` + "\n"
	for _, test := range []struct {
		log  string
		want bool
	}{{denied + allowed, true}, {denied, false}, {allowed, false}, {denied + allowed + completed, false}} {
		path := filepath.Join(t.TempDir(), "run.jsonl")
		if err := os.WriteFile(path, []byte(test.log), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := verifiedPolicyProbe(path)
		if err != nil || got != test.want {
			t.Fatal(got, test.want, err)
		}
	}
}
