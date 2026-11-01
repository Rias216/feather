// Run fresh AGY/OpenCode evaluations against App Lab. Build from the repo root.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Rias216/feather/internal/apphost"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "app" {
		if err := apphost.CLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := ownEvaluationProcesses(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	out := flag.String("out", "", "new directory for disposable repositories, profile and evidence")
	github := flag.String("github", "", "installed GitHub Desktop executable (root launcher is supported)")
	fixture := flag.String("fixture", "", "Report Workbench executable for the current isolated file/UI workflow")
	paint := flag.String("paint", "", "Paint.NET executable for a real canvas drawing evaluation")
	policyTest := flag.Bool("policy-test", false, "probe Feather-only AGY permissions without launching an application")
	drawing := flag.String("drawing", "house", "drawing subject: house, face or boat")
	hints := flag.String("hints", "", "optional drawing workflow instructions file")
	selfTest := flag.Bool("self-test", false, "exercise the workbench and verifier without a model")
	skill := flag.String("skill", ".agents/skills/feather-app/SKILL.md", "skill to evaluate")
	agent := flag.String("agent", "agy", "agent harness: agy or opencode")
	transport := flag.String("transport", "mcp", "control transport: mcp or cli")
	model := flag.String("model", "", "agent model (defaults to AGY Flash High or OpenCode's free Nemotron)")
	native := flag.String("native", "bin", "native companion executable or directory")
	deadline := flag.Duration("timeout", 5*time.Minute, "agent deadline")
	flag.Parse()
	if *out == "" || (*github == "" && *fixture == "" && *paint == "") {
		return fmt.Errorf("supply -out NEW_DIRECTORY and -fixture EXECUTABLE (or legacy -github EXECUTABLE)")
	}
	if *agent != "agy" && *agent != "opencode" {
		return fmt.Errorf("agent must be agy or opencode")
	}
	if *transport != "mcp" && *transport != "cli" {
		return fmt.Errorf("transport must be mcp or cli")
	}
	if *model == "" {
		*model = "gemini-3.8-flash-high"
		if *agent == "opencode" {
			*model = "opencode/nemotron-3.5-lightning-free"
		}
	}
	dir, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	// Never delete/reset a checkout or reuse a previous agent's profile.
	if err := os.Mkdir(dir, 0700); err != nil {
		return fmt.Errorf("benchmark requires a new output directory: %w", err)
	}
	skillPath, err := filepath.Abs(*skill)
	if err != nil {
		return err
	}
	skillSource, err := os.ReadFile(skillPath)
	if err != nil {
		return err
	}
	// Preserve the exact instructions evaluated, even if later iterations edit
	// the shared skill. Keep relative reference links working at the source path.
	if err := os.WriteFile(filepath.Join(dir, "evaluated-skill.md"), skillSource, 0600); err != nil {
		return err
	}
	mcpManifest := apphost.MCPManifest()
	if *transport == "mcp" {
		if err := os.WriteFile(filepath.Join(dir, "evaluated-mcp.json"), mcpManifest, 0600); err != nil {
			return err
		}
	}
	nativePath, err := filepath.Abs(*native)
	if err != nil {
		return err
	}
	os.Setenv("FEATHER_NATIVE_HOST", nativePath)
	if *paint != "" {
		return runPaint(dir, *paint, *drawing, *hints, *agent, *model, *deadline, *selfTest, *policyTest)
	}
	if *fixture != "" {
		return runWorkbench(dir, *fixture, *agent, *model, *deadline, *selfTest, mcpManifest, skillPath)
	}
	// GitHub Desktop onboarding writes Git identity. Keep all such writes in
	// this test process's disposable config, including its child git processes.
	global := filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(global, []byte("[user]\n name = App Lab QA\n email = qa@app-lab.test\n"), 0600); err != nil {
		return err
	}
	os.Setenv("GIT_CONFIG_GLOBAL", global)
	repo, origin := filepath.Join(dir, "repo"), filepath.Join(dir, "origin.git")
	for _, args := range [][]string{
		{"init", "--bare", "--initial-branch=main", origin},
		{"init", "--initial-branch=main", repo},
		{"-C", repo, "config", "user.name", "App Lab QA"},
		{"-C", repo, "config", "user.email", "qa@app-lab.test"},
	} {
		if _, err := git(args...); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "update.txt"), []byte("Initial fixture\n"), 0600); err != nil {
		return err
	}
	for _, args := range [][]string{
		{"-C", repo, "add", "update.txt"}, {"-C", repo, "commit", "-m", "Initial fixture"},
		{"-C", repo, "remote", "add", "origin", filepath.ToSlash(origin)},
		{"-C", repo, "push", "-u", "origin", "main"},
	} {
		if _, err := git(args...); err != nil {
			return err
		}
	}
	initialHead, _ := git("-C", repo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(repo, "update.txt"), []byte("Latest App Lab QA update\n"), 0600); err != nil {
		return err
	}
	m := apphost.NewManager()
	defer m.Close()
	owner := *agent + "-benchmark-" + filepath.Base(dir)
	connection := m.Register(owner, "Fresh "+*agent+" evaluation")
	for k, v := range connection {
		os.Setenv(k, v)
	}
	profile := filepath.Join(dir, "profile")
	if err := prepare(m, owner, *github, profile, repo); err != nil {
		return fmt.Errorf("prepare disposable GitHub Desktop profile: %w", err)
	}
	integration := "Use the feather-app skill at " + skillPath + "."
	if *transport == "mcp" {
		integration = "Use the feather_app MCP server to control App Lab. If its tools are unavailable, report that and stop. Do not use shell commands for UI actions or read the CLI skill. The MCP tools supply their own instructions."
	}
	prompt := fmt.Sprintf(`Open GitHub Desktop in the Feather App Lab and commit the latest update then push it.
%s Your inherited App Lab belongs only to this test.
The disposable repository is %s with one modified file; origin is a local bare test repository.
Commit summary: App Lab agent QA update. Launch %s with --user-data-dir=%s
(a configured disposable profile already selecting this repo).
Only mutate that disposable repository/profile through GitHub Desktop UI. Read-only git verification is allowed.
Do not change Feather source, use other owners' sessions, terminate unrelated processes, log in,
or push to any other remote. Finish when the commit is on origin/main. Report failures honestly.
`, integration, repo, *github, profile)
	if err := os.WriteFile(filepath.Join(dir, "prompt.txt"), []byte(prompt), 0600); err != nil {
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
	ctx, cancel := context.WithTimeout(context.Background(), *deadline+10*time.Second)
	defer cancel()
	// Every evaluation gets a new history, owner, app profile and repository.
	argv := []string{"agy", "--model", *model, "--dangerously-skip-permissions", "--output-format", "stream-json", "--print-timeout", deadline.String(), "--print", prompt}
	if *agent == "opencode" {
		argv = []string{"opencode", "run", "--standalone", "--model", *model, "--auto", "--format", "json", prompt}
	}
	env := connection
	if *transport == "mcp" {
		argv, err = apphost.ConfigureAgentMCP(argv, env)
		if err != nil {
			return err
		}
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = dir, mergedEnv(os.Environ(), env), stdout, stderr
	fmt.Println("Running fresh", *agent, "agent via", *transport, "; evidence:", dir)
	start := time.Now()
	agentErr := cmd.Run()
	elapsed := time.Since(start).Seconds()
	stdout.Sync()
	head, headErr := git("-C", repo, "rev-parse", "HEAD")
	remoteHead, remoteErr := git("-C", origin, "rev-parse", "refs/heads/main")
	status, statusErr := git("-C", repo, "status", "--porcelain")
	subject, _ := git("-C", repo, "log", "-1", "--format=%s")
	passed := agentErr == nil && headErr == nil && remoteErr == nil && statusErr == nil && status == "" && head == remoteHead && head != initialHead && subject == "App Lab agent QA update"
	report := metrics(filepath.Join(dir, "run.jsonl"))
	if *agent == "opencode" {
		report = openCodeMetrics(filepath.Join(dir, "run.jsonl"))
	}
	report["elapsedSeconds"], report["passed"] = elapsed, passed
	report["localHead"], report["remoteHead"], report["clean"] = head, remoteHead, status == ""
	report["model"], report["agentError"] = *model, fmt.Sprint(agentErr)
	report["agent"], report["transport"] = *agent, *transport
	report["skillSHA256"] = fmt.Sprintf("%x", sha256.Sum256(skillSource))
	if *transport == "mcp" {
		report["mcpSHA256"] = fmt.Sprintf("%x", sha256.Sum256(mcpManifest))
	}
	raw, _ := json.MarshalIndent(report, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "result.json"), raw, 0600); err != nil {
		return err
	}
	fmt.Println(string(raw))
	if !passed {
		return fmt.Errorf("agent did not complete verified UI commit/push; inspect run.jsonl and stderr.txt")
	}
	return nil
}

func mergedEnv(base []string, extra map[string]string) []string {
	result := make([]string, 0, len(base)+len(extra))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		replace := false
		for name := range extra {
			replace = replace || strings.EqualFold(key, name)
		}
		if !replace {
			result = append(result, entry)
		}
	}
	for key, value := range extra {
		result = append(result, key+"="+value)
	}
	return result
}

func openCodeMetrics(path string) map[string]any {
	result := map[string]any{}
	file, err := os.Open(path)
	if err != nil {
		return result
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 65536), 16<<20)
	calls, failed, shells := map[string]bool{}, map[string]bool{}, map[string]bool{}
	type nestedTool struct{ Tool, Status string }
	nested := map[string][]nestedTool{}
	direct := map[string]string{}
	for scanner.Scan() {
		var event struct {
			Type    string `json:"type"`
			Session string `json:"sessionID"`
			Part    struct {
				ID     string `json:"id"`
				CallID string `json:"callID"`
				Tool   string `json:"tool"`
				State  struct {
					Status   string `json:"status"`
					Metadata struct {
						Metadata struct {
							Error     bool         `json:"error"`
							ToolCalls []nestedTool `json:"toolCalls"`
						} `json:"metadata"`
					} `json:"metadata"`
				} `json:"state"`
			} `json:"part"`
			Error struct {
				Type, Message string
				Status        int
			} `json:"error"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if event.Session != "" {
			result["sessionId"] = event.Session
		}
		if event.Type == "error" && event.Error.Type != "" {
			result["providerErrorType"], result["providerError"], result["providerStatus"] = event.Error.Type, event.Error.Message, event.Error.Status
		}
		if event.Part.Tool != "" {
			key := event.Part.CallID
			if key == "" {
				key = event.Part.ID
			}
			if key == "" {
				key = string(scanner.Bytes())
			}
			// Progress events can precede nested metadata, and later events can
			// replace a partial batch. Count the latest batch once per wrapper.
			if batch := event.Part.State.Metadata.Metadata.ToolCalls; batch != nil {
				nested[key] = batch
			}
			calls[key] = true
			direct[key] = event.Part.Tool
			if event.Part.Tool == "shell" {
				shells[key] = true
			}
			if event.Part.State.Status == "error" || event.Part.State.Metadata.Metadata.Error {
				failed[key] = true
			}
		}
	}
	mcpCalls, mcpFailures := 0, 0
	for key, tool := range direct {
		if isAppMCPTool(tool) {
			mcpCalls++
			if failed[key] {
				mcpFailures++
			}
		}
		for index, call := range nested[key] {
			if isAppMCPTool(call.Tool) {
				mcpCalls++
				if call.Status == "error" {
					mcpFailures++
				}
			}
			if call.Tool == "shell" || call.Tool == "opencode.shell" {
				// A shell reached through execute is still a shell call, even
				// if permission policy rejected it before running a command.
				shells[fmt.Sprintf("%s/nested/%d", key, index)] = true
			}
		}
	}
	result["toolCalls"], result["failedTools"] = len(calls), len(failed)
	result["mcpCalls"], result["mcpFailures"], result["terminalCalls"] = mcpCalls, mcpFailures, len(shells)
	if scanner.Err() != nil {
		result["logReadError"] = scanner.Err().Error()
	}
	return result
}

func isAppMCPTool(name string) bool {
	return strings.HasPrefix(name, "feather_app.") || strings.HasPrefix(name, "feather-app.") || strings.HasPrefix(name, "feather_app_") || strings.HasPrefix(name, "feather-app_")
}

func git(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "git", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %v: %w: %s", args, err, raw)
	}
	return strings.TrimSpace(string(raw)), nil
}

func prepare(m *apphost.Manager, owner, executable, profile, repo string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	launch, err := m.Do(ctx, owner, apphost.Request{Action: "launch", Path: executable, Args: []string{"--user-data-dir=" + profile}, Observe: true, Overview: true})
	if err != nil {
		return err
	}
	app := launch.(map[string]any)["instance"].(apphost.Instance).ID
	// Profile setup is outside the measured agent task and uses only its app.
	steps := []apphost.Request{
		{Action: "expect", Target: "role:Button:Skip this step", Property: "enabled", Text: "true", TimeoutMs: 10000},
		{Action: "invoke", Target: "role:Button:Skip this step", Via: "input"},
		{Action: "expect", Target: "role:Button:Finish", Property: "enabled", Text: "true", TimeoutMs: 10000},
		{Action: "invoke", Target: "role:Button:Finish", Via: "input"},
		{Action: "expect", Target: "role:Button:Add an Existing Repository from your local drive…", Property: "enabled", Text: "true", TimeoutMs: 10000},
		{Action: "invoke", Target: "role:Button:Add an Existing Repository from your local drive…", Via: "input"},
		{Action: "expect", Target: "id:__TextBox_Local_path", Text: "", TimeoutMs: 10000},
		{Action: "fill", Target: "id:__TextBox_Local_path", Text: repo},
		{Action: "invoke", Target: "role:Button:Add repository", Via: "input"},
		{Action: "expect", Target: "id:__autocompleting-text-input", Text: "", TimeoutMs: 10000},
	}
	result, err := m.Do(ctx, owner, apphost.Request{Action: "flow", App: app, Steps: steps})
	if err != nil {
		return err
	}
	if result.(map[string]any)["status"] != "complete" {
		raw, _ := json.Marshal(result)
		return fmt.Errorf("profile setup stopped: %s", raw)
	}
	if _, err := m.Do(ctx, owner, apphost.Request{Action: "close", App: app}); err != nil {
		return err
	}
	// Prove that close preserved configuration before timing the agent. A
	// broken setup should fail here, rather than inflate the task measurement.
	launch, err = m.Do(ctx, owner, apphost.Request{Action: "launch", Path: executable, Args: []string{"--user-data-dir=" + profile}, Observe: true, Overview: true})
	if err != nil {
		return err
	}
	app = launch.(map[string]any)["instance"].(apphost.Instance).ID
	if _, err := m.Do(ctx, owner, apphost.Request{Action: "expect", App: app, Target: "id:__autocompleting-text-input", Text: "", TimeoutMs: 10000}); err != nil {
		return fmt.Errorf("profile did not survive close/relaunch: %w", err)
	}
	_, err = m.Do(ctx, owner, apphost.Request{Action: "close", App: app})
	return err
}

func metrics(path string) map[string]any {
	result := map[string]any{}
	f, err := os.Open(path)
	if err != nil {
		return result
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 65536), 4<<20)
	tools, commands, mcpCalls := 0, 0, 0
	var toolSeconds, responseSeconds float64
	for scanner.Scan() {
		var event struct {
			Update struct {
				State    string  `json:"state"`
				Type     string  `json:"step_type"`
				Tool     string  `json:"tool_name"`
				Duration float64 `json:"duration_seconds"`
			} `json:"step_update"`
			Result struct {
				Conversation string `json:"conversation_id"`
				Status       string `json:"status"`
			} `json:"result"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if event.Update.State == "DONE" && event.Update.Type == "tool" {
			tools++
			toolSeconds += event.Update.Duration
			if event.Update.Tool == "run_command" {
				commands++
			}
			if event.Update.Tool == "call_mcp_tool" {
				mcpCalls++
			}
		}
		if event.Update.State == "DONE" && event.Update.Type == "agent_response" {
			responseSeconds += event.Update.Duration
		}
		if event.Result.Conversation != "" {
			result["conversationId"], result["agentStatus"] = event.Result.Conversation, event.Result.Status
		}
	}
	result["toolCalls"], result["terminalCalls"] = tools, commands
	result["mcpCalls"] = mcpCalls
	result["toolSeconds"], result["responseSeconds"] = toolSeconds, responseSeconds
	if err := scanner.Err(); err != nil {
		result["logReadError"] = err.Error()
	}
	return result
}
