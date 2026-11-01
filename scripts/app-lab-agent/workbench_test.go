package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Rias216/feather/internal/apphost"
)

func TestTraceForwardsAuthenticatedOwnerAndRecordsPlainTextErrors(t *testing.T) {
	m := apphost.NewManager()
	defer m.Close()
	connection := m.Register("trace-test", "test")
	file, err := os.Create(filepath.Join(t.TempDir(), "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	proxy, trace := traceConnection(connection, file)
	defer proxy.Close()
	for _, test := range []struct {
		token  string
		status int
	}{{connection["FEATHER_APP_TOKEN"], http.StatusOK}, {"wrong", http.StatusUnauthorized}} {
		req, err := http.NewRequest("POST", connection["FEATHER_APP_URL"]+"/action", bytes.NewBufferString(`{"action":"list"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+test.token)
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != test.status {
			t.Fatalf("HTTP %d: %s", response.StatusCode, body)
		}
	}
	if len(trace.entries) != 2 {
		t.Fatal(trace.entries)
	}
	log, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(log, []byte(connection["FEATHER_APP_TOKEN"])) {
		t.Fatal("trace leaked auth header")
	}
	for _, line := range bytes.Split(bytes.TrimSpace(log), []byte("\n")) {
		if !json.Valid(line) {
			t.Fatalf("invalid trace record: %s", line)
		}
	}
}

func TestEvaluationProfileDeniesHostToolsAndRetainsNestedMCP(t *testing.T) {
	var config struct {
		Agents map[string]struct {
			Permissions []struct{ Action, Resource, Effect string }
		}
	}
	if err := json.Unmarshal([]byte(workbenchOpenCodeConfig()), &config); err != nil {
		t.Fatal(err)
	}
	rules := config.Agents["app-lab-eval"].Permissions
	for _, test := range []struct{ action, effect string }{{"read", "deny"}, {"shell", "deny"}, {"edit", "deny"}, {"subagent", "deny"}, {"external_directory", "deny"}, {"execute", "allow"}, {"feather_app_app", "allow"}} {
		got := ""
		for _, rule := range rules {
			if rule.Action == "*" || rule.Action == test.action {
				got = rule.Effect
			}
		}
		if got != test.effect {
			t.Errorf("%s=%s, want %s", test.action, got, test.effect)
		}
	}
}

func TestEvaluationAllowsOnlySelectedTransfersAndDefaultBoundary(t *testing.T) {
	dir := t.TempDir()
	exe, source, destination := filepath.Join(dir, "fixture.exe"), filepath.Join(dir, "data.csv"), filepath.Join(dir, "report.txt")
	for _, test := range []struct {
		req     apphost.Request
		allowed bool
	}{
		{apphost.Request{Action: "launch", Path: exe}, true},
		{apphost.Request{Action: "launch", Path: exe, Mode: "isolated"}, true},
		{apphost.Request{Action: "launch", Path: exe, Mode: "desktop"}, false},
		{apphost.Request{Action: "launch", Path: exe, Package: dir}, false},
		{apphost.Request{Action: "launch", Path: exe, Args: []string{"--arbitrary"}}, false},
		{apphost.Request{Action: "import", Path: source}, true},
		{apphost.Request{Action: "import", Path: filepath.Join(dir, "unselected.json")}, false},
		{apphost.Request{Action: "export", Path: "reports/result.txt", Destination: destination}, true},
		{apphost.Request{Action: "export", Destination: filepath.Join(dir, "unselected.txt")}, false},
		{apphost.Request{Action: "attach", Target: "other app"}, false},
		{apphost.Request{Action: "exec", Text: "write output directly"}, false},
		{apphost.Request{Action: "flow"}, true},
	} {
		if err := workbenchRequestAllowed(test.req, exe, source, destination); (err == nil) != test.allowed {
			t.Errorf("%+v: %v", test.req, err)
		}
	}
}

func TestEvaluationRestoresAGYConfigWithoutOverwritingConcurrentChanges(t *testing.T) {
	directory := t.TempDir()
	t.Setenv("ANTIGRAVITY_GEMINI_DIR", directory)
	path := filepath.Join(directory, "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	previous := []byte("{\"mcpServers\":{\"other\":{\"command\":\"keep\"}}}\n")
	if err := os.WriteFile(path, previous, 0600); err != nil {
		t.Fatal(err)
	}
	for _, concurrent := range []bool{false, true} {
		restore, err := preserveAGYConfig("agy")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = apphost.ConfigureAgentMCP([]string{"agy"}, map[string]string{"ANTIGRAVITY_GEMINI_DIR": directory, "FEATHER_APP_HELPER": filepath.Join(directory, "feather-eval.exe")}); err != nil {
			t.Fatal(err)
		}
		sealAGYConfig()
		want := previous
		if concurrent {
			want = []byte(`{"mcpServers":{"newer":{"command":"preserve concurrent edit"}}}`)
			if err = os.WriteFile(path, want, 0600); err != nil {
				t.Fatal(err)
			}
		}
		restore()
		actual, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(actual, want) {
			t.Fatalf("config changed: %s %v", actual, err)
		}
	}
	// No global state should affect another test or the evaluator's next run.
	agyRestorePath = ""
	agyConfigured = nil
}
