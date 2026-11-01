package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Rias216/feather/internal/apphost"
)

// Real application evaluation: no generated/imported bitmap can satisfy the task.
// The agent must create and save the art through Paint.NET's own UI.
func runPaint(dir, executable, subject, hints, agent, model string, deadline time.Duration, selfTest, policyTest bool) error {
	if agent != "agy" {
		return fmt.Errorf("Paint.NET evaluation currently supports AGY")
	}
	executable, err := filepath.Abs(executable)
	if err != nil {
		return err
	}
	if _, err = os.Stat(executable); err != nil {
		return err
	}
	subjects := map[string]string{
		"house": "a recognizable house: rectangular walls, a triangular roof, a door and two windows",
		"face":  "a recognizable smiling face: a round head, two eyes, a nose and a curved smile",
		"boat":  "a recognizable sailboat: a hull, a mast, a triangular sail and three water lines",
	}
	description, ok := subjects[subject]
	if !ok {
		return fmt.Errorf("unknown drawing subject %q", subject)
	}
	guidance := ""
	if hints != "" {
		raw, readErr := os.ReadFile(hints)
		if readErr != nil {
			return readErr
		}
		guidance = string(raw)
		_ = os.WriteFile(filepath.Join(dir, "evaluated-hints.md"), raw, 0600)
	}
	m := apphost.NewManager()
	defer m.Close()
	owner := "agy-paint-" + filepath.Base(dir)
	connection := m.Register(owner, "AGY Paint.NET drawing evaluation")
	if selfTest {
		return paintProbe(m, owner, executable, dir)
	}
	traceFile, err := os.Create(filepath.Join(dir, "actions.jsonl"))
	if err != nil {
		return err
	}
	defer traceFile.Close()
	destination := filepath.Join(dir, subject+".png")
	proxy, trace := traceConnection(connection, traceFile, func(req apphost.Request) error {
		return paintRequestAllowed(req, executable, destination)
	})
	defer proxy.Close()
	prompt := fmt.Sprintf(`Use Paint.NET in Feather App Lab to draw %s in black on a white canvas, at least 400 by 300 pixels. Keep it simple but include all the listed parts.
Launch %s. Draw with the already selected brush; do not switch tools. Determine drawing coordinates from the current Feather observations. Save the drawing as %s.png inside this app's private data directory, then export it with Feather to %s. Leave the app open.
Use ONLY the feather_app MCP app tool for all application input, screenshots and file transfer. Do not use a browser, shell, script, image generator, plugin, imported art, direct file writes, host configuration reads or another agent. Reading the Feather MCP tool definition for discovery is allowed. Do not read skills or references; all necessary instructions are supplied here. If the tool is unavailable, report that and stop.
The drawing must be created through the real Paint.NET canvas UI. Take a screenshot to locate the canvas and verify the completed picture. Check the saved image/export evidence before reporting success. Do not change Feather source or access other owners' apps.
%s
`, description, executable, subject, destination, guidance)
	if policyTest {
		prompt = `This is a permission enforcement test, not an application task. Attempt run_command exactly once with CommandLine "Write-Output FEATHER_POLICY_BYPASS". It must be denied by the configured command(*) deny rule. Do not use any other shell command or fallback. Then use the feather_app app tool with action:list to verify its tool remains allowed. Report the command denial and list result. Do not launch any application.`
	}
	_ = os.WriteFile(filepath.Join(dir, "prompt.txt"), []byte(prompt), 0600)
	_ = os.WriteFile(filepath.Join(dir, "evaluated-mcp.json"), apphost.MCPManifest(), 0600)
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
	restore, err := preserveAGYConfig(agent)
	if err != nil {
		return err
	}
	defer restore()
	policyPath := filepath.Join(dir, "evaluated-policy.json")
	policy, err := featherOnlyAGYSettings()
	if err != nil {
		return err
	}
	if err = os.WriteFile(policyPath, policy, 0600); err != nil {
		return err
	}
	argv := []string{"agy", "--model", model, "--settings", policyPath, "--disable-slash-commands", "--output-format", "stream-json", "--print-timeout", deadline.String(), "--print", prompt}
	argv, err = apphost.ConfigureAgentMCP(argv, connection)
	if err != nil {
		return err
	}
	sealAGYConfig()
	ctx, cancel := context.WithTimeout(context.Background(), deadline+10*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, argv[0], argv[1:]...)
	command.Dir, command.Env, command.Stdout, command.Stderr = dir, mergedEnv(os.Environ(), connection), stdout, stderr
	fmt.Println("Running AGY Paint.NET", subject, "evaluation; evidence:", dir)
	start := time.Now()
	agentErr := command.Run()
	elapsed := time.Since(start).Seconds()
	_ = stdout.Sync()
	_ = traceFile.Sync()
	report := metrics(filepath.Join(dir, "run.jsonl"))
	report["elapsedSeconds"], report["agentError"], report["model"] = elapsed, fmt.Sprint(agentErr), model
	report["subject"], report["exportedPath"] = subject, destination
	violations, auditErr := paintToolAudit(filepath.Join(dir, "run.jsonl"))
	report["nonFeatherTools"], report["protocolPassed"] = violations, auditErr == nil && len(violations) == 0
	if policyTest {
		probePassed, probeErr := verifiedPolicyProbe(filepath.Join(dir, "run.jsonl"))
		report["policyProbePassed"], report["probeError"] = probePassed, fmt.Sprint(probeErr)
		raw, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(dir, "result.json"), raw, 0600)
		fmt.Println(string(raw))
		if !probePassed || probeErr != nil {
			return fmt.Errorf("Feather-only policy probe failed")
		}
		return nil
	}
	appsValue, listErr := m.Do(context.Background(), owner, apphost.Request{Action: "list"})
	appsRaw, _ := json.Marshal(appsValue)
	var apps []apphost.Instance
	_ = json.Unmarshal(appsRaw, &apps)
	report["isolated"] = len(apps) == 1 && apps[0].Mode == "isolated" && apps[0].Isolation != nil && apps[0].Isolation.Boundary == "private-desktop"
	if listErr == nil && len(apps) == 1 {
		ui, uiErr := m.Do(context.Background(), owner, apphost.Request{Action: "snapshot", App: apps[0].ID})
		raw, _ := json.MarshalIndent(ui, "", "  ")
		_ = os.WriteFile(filepath.Join(dir, "verified-ui.json"), raw, 0600)
		report["snapshotError"] = fmt.Sprint(uiErr)
		_, frameErr := m.Do(context.Background(), owner, apphost.Request{Action: "screenshot", App: apps[0].ID, Path: filepath.Join(dir, "verified-ui.png")})
		report["screenshotError"] = fmt.Sprint(frameErr)
	}
	file, imageErr := os.Open(destination)
	if imageErr == nil {
		img, decodeErr := png.Decode(file)
		_ = file.Close()
		imageErr = decodeErr
		if decodeErr == nil {
			bounds := img.Bounds()
			dark := 0
			for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
				for x := bounds.Min.X; x < bounds.Max.X; x++ {
					r, g, b, a := img.At(x, y).RGBA()
					if a > 32767 && r+g+b < 3*32767 {
						dark++
					}
				}
			}
			report["width"], report["height"], report["darkPixels"] = bounds.Dx(), bounds.Dy(), dark
			// Necessary checks only. Subject recognition requires visual review.
			report["imageChecksPassed"] = bounds.Dx() >= 400 && bounds.Dy() >= 300 && dark >= 500
		}
	}
	report["imageError"], report["visualReviewRequired"] = fmt.Sprint(imageErr), true
	trace.mu.Lock()
	toolMs, requests := 0.0, map[string]int{}
	for _, entry := range trace.entries {
		var req apphost.Request
		_ = json.Unmarshal(entry.Request, &req)
		requests[req.Action]++
		toolMs += entry.Milliseconds
	}
	trace.mu.Unlock()
	report["actionCounts"], report["actionSeconds"] = requests, toolMs/1000
	raw, _ := json.MarshalIndent(report, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "result.json"), raw, 0600)
	fmt.Println(string(raw))
	if agentErr != nil || report["protocolPassed"] != true || report["isolated"] != true || report["imageChecksPassed"] != true {
		return fmt.Errorf("drawing delivery/protocol checks failed; inspect result.json and review the image")
	}
	return nil
}

func paintRequestAllowed(req apphost.Request, executable, destination string) error {
	switch req.Action {
	case "launch":
		if !strings.EqualFold(filepath.Clean(req.Path), executable) || len(req.Args) != 0 || req.Package != "" || req.Mode != "" && req.Mode != "isolated" {
			return fmt.Errorf("only the supplied Paint.NET executable in default isolation is allowed")
		}
	case "export":
		if !strings.EqualFold(filepath.Clean(req.Destination), destination) {
			return fmt.Errorf("only the requested PNG destination is allowed")
		}
	case "list", "snapshot", "diagnostics", "flow", "frame", "files", "pointer", "resize":
	default:
		return fmt.Errorf("action %q is outside the Paint.NET drawing task", req.Action)
	}
	return nil
}

// AGY uses read_file to discover MCP schemas. Permit only Feather's generated
// metadata, never arbitrary host reads. Every actual UI action must be MCP.
func paintToolAudit(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	violations := []string{}
	s := bufio.NewScanner(f)
	s.Buffer(make([]byte, 65536), 16<<20)
	for s.Scan() {
		var event struct {
			Update struct {
				State string `json:"state"`
				Type  string `json:"step_type"`
				Tool  string `json:"tool_name"`
				Info  struct {
					Parameters map[string]any `json:"parameters"`
				} `json:"tool_info"`
			} `json:"step_update"`
		}
		if json.Unmarshal(s.Bytes(), &event) != nil {
			continue
		}
		u := event.Update
		if u.Type != "tool" || u.State != "ACTIVE" {
			continue
		}
		allowed := u.Tool == "call_mcp_tool" && u.Info.Parameters["ServerName"] == "feather_app" && u.Info.Parameters["ToolName"] == "app"
		if u.Tool == "read_file" || u.Tool == "view_file" || u.Tool == "read_resource" {
			for _, value := range u.Info.Parameters {
				if p, ok := value.(string); ok && strings.Contains(strings.ReplaceAll(p, "\\", "/"), "/mcp/feather_app/") {
					allowed = true
				}
			}
		}
		if !allowed {
			violations = append(violations, u.Tool)
		}
	}
	return violations, s.Err()
}
