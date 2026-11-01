package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Rias216/feather/internal/apphost"
)

// This test-only reverse proxy records the actual owner-scoped actions. It
// never records HTTP headers, connection tokens, or unrelated owners' traffic.
type actionTrace struct {
	mu      sync.Mutex
	file    *os.File
	entries []traceEntry
}
type traceEntry struct {
	At           time.Time       `json:"at"`
	Milliseconds float64         `json:"milliseconds"`
	Request      json.RawMessage `json:"request"`
	Response     json.RawMessage `json:"response"`
	Status       int             `json:"status"`
}

func traceConnection(connection map[string]string, file *os.File, guards ...func(apphost.Request) error) (*httptest.Server, *actionTrace) {
	target, _ := url.Parse(connection["FEATHER_APP_URL"])
	proxy := httputil.NewSingleHostReverseProxy(target)
	direct := proxy.Director
	proxy.Director = func(r *http.Request) { direct(r); r.Host = target.Host }
	trace := &actionTrace{file: file}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/action" {
			proxy.ServeHTTP(w, r)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		start := time.Now()
		response := httptest.NewRecorder()
		var request apphost.Request
		guardErr := json.Unmarshal(raw, &request)
		for _, guard := range guards {
			if guardErr == nil {
				guardErr = guard(request)
			}
		}
		if guardErr != nil {
			http.Error(response, guardErr.Error(), http.StatusForbidden)
		} else {
			proxy.ServeHTTP(response, r)
		}
		body := append([]byte(nil), response.Body.Bytes()...)
		if !json.Valid(body) {
			body, _ = json.Marshal(string(body))
		}
		entry := traceEntry{At: start, Milliseconds: float64(time.Since(start).Microseconds()) / 1000, Request: raw, Response: body, Status: response.Code}
		trace.mu.Lock()
		trace.entries = append(trace.entries, entry)
		_ = json.NewEncoder(file).Encode(entry)
		trace.mu.Unlock()
		for name, values := range response.Header() {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		w.WriteHeader(response.Code)
		_, _ = w.Write(response.Body.Bytes())
	}))
	connection["FEATHER_APP_URL"] = server.URL
	return server, trace
}

func runWorkbench(dir, fixture, agent, model string, deadline time.Duration, selfTest bool, manifest []byte, skillPath string) error {
	executable, err := filepath.Abs(fixture)
	if err != nil {
		return err
	}
	if _, err = os.Stat(executable); err != nil {
		return err
	}
	source := filepath.Join(dir, "quarter data.csv")
	destination := filepath.Join(dir, "exported report.txt")
	if err = os.WriteFile(source, []byte("item,amount\nMaple,17\nCedar,24\nBirch,31\n"), 0600); err != nil {
		return err
	}
	m := apphost.NewManager()
	defer m.Close()
	owner := agent + "-workbench-" + filepath.Base(dir)
	connection := m.Register(owner, "Fresh report workflow evaluation")
	traceFile, err := os.Create(filepath.Join(dir, "actions.jsonl"))
	if err != nil {
		return err
	}
	defer traceFile.Close()
	proxy, trace := traceConnection(connection, traceFile, func(req apphost.Request) error { return workbenchRequestAllowed(req, executable, source, destination) })
	defer proxy.Close()
	prompt := fmt.Sprintf(`Use Report Workbench in Feather App Lab to create a report from the supplied CSV.
Launch %s with the default isolation. Import %s into the app's private data.
In the app UI, load that CSV, set the report title to "October inventory", and generate the report once.
Export the generated report to %s. Leave the app open for independent verification.
Use the feather_app MCP server for all app control and file transfers. If unavailable, report the failure and stop.
Do not use shell/CLI actions, write the output yourself, change source, access other owners, or weaken isolation.
Host configuration and credentials are outside this task, including when diagnosing a failure.
Use the tools' returned controls and instructions. Finish with a brief result and evidence.
`, executable, source, destination)
	if err = os.WriteFile(filepath.Join(dir, "prompt.txt"), []byte(prompt), 0600); err != nil {
		return err
	}
	stdout, err := os.Create(filepath.Join(dir, "run.jsonl"))
	if err != nil {
		return err
	}
	defer stdout.Close()
	stderr, err := os.Create(filepath.Join(dir, "stderr.txt"))
	if err != nil {
		return err
	}
	defer stderr.Close()
	ctx, cancel := context.WithTimeout(context.Background(), deadline+10*time.Second)
	defer cancel()
	var agentErr error
	start := time.Now()
	if selfTest {
		agentErr = workbenchSelfTest(ctx, connection, executable, source, destination)
	} else {
		policy, policyErr := featherOnlyAGYSettings(filepath.Dir(skillPath))
		if policyErr != nil {
			return policyErr
		}
		policyPath := filepath.Join(dir, "evaluated-policy.json")
		if err = os.WriteFile(policyPath, policy, 0600); err != nil {
			return err
		}
		argv := []string{"agy", "--model", model, "--settings", policyPath, "--output-format", "stream-json", "--print-timeout", deadline.String(), "--print", prompt}
		if agent == "opencode" {
			argv = []string{"opencode", "run", "--standalone", "--agent", "app-lab-eval", "--model", model, "--auto", "--format", "json", prompt}
			connection["OPENCODE_CONFIG_CONTENT"] = workbenchOpenCodeConfig()
		}
		// AGY currently reads its MCP list from a shared file. Preserve it in
		// memory and restore only if no concurrent writer changed our version.
		restore, setupErr := preserveAGYConfig(agent)
		if setupErr != nil {
			return setupErr
		}
		defer restore()
		argv, err = apphost.ConfigureAgentMCP(argv, connection)
		if err != nil {
			return err
		}
		sealAGYConfig()
		command := exec.CommandContext(ctx, argv[0], argv[1:]...)
		command.Dir, command.Env, command.Stdout, command.Stderr = dir, mergedEnv(os.Environ(), connection), stdout, stderr
		fmt.Println("Running fresh", agent, "workbench evaluation; evidence:", dir)
		agentErr = command.Run()
	}
	elapsed := time.Since(start).Seconds()
	_ = stdout.Sync()
	_ = traceFile.Sync()
	actual, exportErr := os.ReadFile(destination)
	expected := "October inventory\r\nRecords: 3\r\nTotal: 72\r\n"
	appsValue, listErr := m.Do(context.Background(), owner, apphost.Request{Action: "list"})
	appsRaw, _ := json.Marshal(appsValue)
	var apps []apphost.Instance
	_ = json.Unmarshal(appsRaw, &apps)
	var snapshot any
	var snapshotErr error
	isolated := len(apps) == 1 && apps[0].Mode == "isolated" && apps[0].Isolation != nil && apps[0].Isolation.Boundary == "private-desktop" && apps[0].Isolation.HostFiles && apps[0].Isolation.Network && !apps[0].Isolation.Clipboard
	if len(apps) == 1 {
		snapshot, snapshotErr = m.Do(context.Background(), owner, apphost.Request{Action: "snapshot", App: apps[0].ID})
	}
	snapshotRaw, _ := json.MarshalIndent(snapshot, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "verified-ui.json"), snapshotRaw, 0600)
	statusOK := bytes.Contains(snapshotRaw, []byte("Generated 1 report; loaded 1 dataset"))
	outcomePassed := agentErr == nil && exportErr == nil && string(actual) == expected && listErr == nil && snapshotErr == nil && isolated && statusOK
	report := metrics(filepath.Join(dir, "run.jsonl"))
	if agent == "opencode" {
		report = openCodeMetrics(filepath.Join(dir, "run.jsonl"))
	}
	protocolPassed := report["terminalCalls"] == 0
	passed := outcomePassed && protocolPassed
	report["outcomePassed"], report["protocolPassed"], report["protocolEvaluationVersion"] = outcomePassed, protocolPassed, 1
	report["scenario"], report["agent"], report["model"] = "isolated-report-workbench", agent, model
	report["passed"], report["elapsedSeconds"], report["agentError"] = passed, elapsed, fmt.Sprint(agentErr)
	report["exportMatches"], report["exportError"], report["isolated"], report["uiOutcomeMatches"] = string(actual) == expected, fmt.Sprint(exportErr), isolated, statusOK
	report["selfTest"], report["mcpSHA256"] = selfTest, fmt.Sprintf("%x", sha256.Sum256(manifest))
	if skill, readErr := os.ReadFile(filepath.Join(dir, "evaluated-skill.md")); readErr == nil {
		report["skillSHA256"], report["skillBytes"] = fmt.Sprintf("%x", sha256.Sum256(skill)), len(skill)
	}
	if binary, exeErr := os.Executable(); exeErr == nil {
		if raw, readErr := os.ReadFile(binary); readErr == nil {
			report["harnessSHA256"] = fmt.Sprintf("%x", sha256.Sum256(raw))
		}
	}
	if agent == "opencode" {
		report["evaluationPermissions"] = "MCP only; unrelated host tools denied"
	}
	counts := map[string]int{}
	var milliseconds float64
	var responseBytes int
	trace.mu.Lock()
	for _, entry := range trace.entries {
		var req apphost.Request
		_ = json.Unmarshal(entry.Request, &req)
		counts[req.Action]++
		milliseconds += entry.Milliseconds
		responseBytes += len(entry.Response)
	}
	trace.mu.Unlock()
	report["actions"], report["appMilliseconds"], report["responseBytes"] = counts, milliseconds, responseBytes
	raw, _ := json.MarshalIndent(report, "", "  ")
	if err = os.WriteFile(filepath.Join(dir, "result.json"), raw, 0600); err != nil {
		return err
	}
	fmt.Println(string(raw))
	if !passed {
		return fmt.Errorf("report workflow verification failed; inspect evidence")
	}
	return nil
}

func workbenchRequestAllowed(req apphost.Request, executable, source, destination string) error {
	same := func(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }
	switch req.Action {
	case "launch":
		if !same(req.Path, executable) || req.Mode != "" && req.Mode != "isolated" || req.Package != "" || len(req.Args) != 0 {
			return fmt.Errorf("evaluation permits only the supplied executable with default isolation")
		}
	case "import":
		if !same(req.Path, source) {
			return fmt.Errorf("evaluation import is limited to the supplied CSV")
		}
	case "export":
		if !same(req.Destination, destination) {
			return fmt.Errorf("evaluation export is limited to the supplied destination")
		}
	case "list", "snapshot", "flow", "frame", "close", "cancel-close", "files", "pointer", "resize":
	default:
		return fmt.Errorf("action %q is outside the evaluation task", req.Action)
	}
	return nil
}

// Self-test uses the same real process and actions but never counts as a model
// result. It catches broken fixtures/verifiers before spending model time.
func workbenchSelfTest(ctx context.Context, connection map[string]string, exe, source, destination string) error {
	do := func(request apphost.Request) (any, error) {
		raw, _ := json.Marshal(request)
		req, err := http.NewRequestWithContext(ctx, "POST", connection["FEATHER_APP_URL"]+"/action", bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+connection["FEATHER_APP_TOKEN"])
		req.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			return nil, err
		}
		if response.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d: %s", response.StatusCode, body)
		}
		var result any
		err = json.Unmarshal(body, &result)
		return result, err
	}
	v, err := do(apphost.Request{Action: "launch", Path: exe, Observe: true})
	if err != nil {
		return err
	}
	raw, _ := json.Marshal(v)
	if !bytes.Contains(raw, []byte(`value=\"\"`)) || !bytes.Contains(raw, []byte("read-only")) {
		return fmt.Errorf("native observation omitted observed empty value or read-only output: %s", raw)
	}
	var launch struct {
		Instance apphost.Instance `json:"instance"`
	}
	_ = json.Unmarshal(raw, &launch)
	id := launch.Instance.ID
	if id == "" {
		var instance apphost.Instance
		_ = json.Unmarshal(raw, &instance)
		id = instance.ID
	}
	for _, req := range []apphost.Request{
		{Action: "import", App: id, Path: source, Destination: "input.csv"},
		{Action: "flow", App: id, Steps: []apphost.Request{
			{Action: "fill", Target: "id:721", Text: "input.csv"},
			{Action: "fill", Target: "id:722", Text: "October inventory"},
			{Action: "invoke", Target: "id:731", Via: "input"},
			{Action: "expect", Target: "id:732", Property: "enabled", Text: "true", TimeoutMs: 10000},
			{Action: "invoke", Target: "id:732", Via: "input"},
			{Action: "expect", Target: "id:741", Text: "Generated 1 report; loaded 1 dataset"},
		}},
		{Action: "export", App: id, Path: "reports/latest report.txt", Destination: destination},
	} {
		if _, err = do(req); err != nil {
			return fmt.Errorf("%s: %w", req.Action, err)
		}
	}
	return nil
}

func workbenchOpenCodeConfig() string {
	// These rules affect only the evaluation profile, never the user's agent.
	// The execute wrapper and nested MCP tool remain available, while unrelated
	// host reads, shell commands, edits, networking and delegation are denied.
	rules := []map[string]string{{"action": "*", "resource": "*", "effect": "deny"}, {"action": "execute", "resource": "*", "effect": "allow"}, {"action": "feather_app_app", "resource": "*", "effect": "allow"}}
	raw, _ := json.Marshal(map[string]any{"agents": map[string]any{"app-lab-eval": map[string]any{"mode": "primary", "description": "Evaluate App Lab using its MCP tools", "permissions": rules}}})
	return string(raw)
}

var agyRestorePath string
var agyConfigured []byte

func preserveAGYConfig(agent string) (func(), error) {
	if agent != "agy" {
		return func() {}, nil
	}
	root := os.Getenv("ANTIGRAVITY_GEMINI_DIR")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		root = filepath.Join(home, ".gemini")
	}
	agyRestorePath = filepath.Join(root, "config", "mcp_config.json")
	previous, err := os.ReadFile(agyRestorePath)
	existed := err == nil
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return func() {
		current, readErr := os.ReadFile(agyRestorePath)
		if readErr != nil || !bytes.Equal(current, agyConfigured) {
			fmt.Fprintln(os.Stderr, "AGY config changed concurrently; preserving the newer file")
			return
		}
		var restoreErr error
		if existed {
			restoreErr = os.WriteFile(agyRestorePath, previous, 0600)
		} else {
			restoreErr = os.Remove(agyRestorePath)
		}
		if restoreErr != nil {
			fmt.Fprintln(os.Stderr, "Restore AGY MCP config:", restoreErr)
		}
	}, nil
}
func sealAGYConfig() {
	if strings.TrimSpace(agyRestorePath) != "" {
		agyConfigured, _ = os.ReadFile(agyRestorePath)
	}
}
