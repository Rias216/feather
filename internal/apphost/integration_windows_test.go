//go:build windows

package apphost

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// These tests only launch processes owned by their private desktops. Enable
// them after building scripts/build-native.ps1; they need an interactive user
// session, but never attach to or control the user's desktop applications.
func integrationManager(t *testing.T) (*Manager, string, context.Context) {
	t.Helper()
	if os.Getenv("FEATHER_APP_INTEGRATION") != "1" {
		t.Skip("set FEATHER_APP_INTEGRATION=1 to exercise private Windows desktops")
	}
	bin, err := filepath.Abs("../../bin")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FEATHER_NATIVE_HOST", bin)
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("FEATHER_APP_SESSIONS_DIR", t.TempDir())
	fixture := filepath.Join(t.TempDir(), "audit-app.exe")
	source, err := filepath.Abs(filepath.Join("testdata", "audit_app.cs"))
	if err != nil {
		t.Fatal(err)
	}
	csc := filepath.Join(os.Getenv("WINDIR"), "Microsoft.NET", "Framework64", "v4.0.30319", "csc.exe")
	cmd := exec.Command(csc, "/nologo", "/target:winexe", "/out:"+fixture, "/r:System.Windows.Forms.dll", "/r:System.Drawing.dll", source)
	cmd.SysProcAttr = execHideWindow()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile fixture: %v\n%s", err, out)
	}
	m := NewManager()
	m.Register("audit", "Audit")
	t.Cleanup(m.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	return m, fixture, ctx
}

func integrationAction(t *testing.T, m *Manager, ctx context.Context, req Request) any {
	t.Helper()
	value, err := m.Do(ctx, "audit", req)
	if err != nil {
		t.Fatalf("%s (%s): %v", req.Action, req.App, err)
	}
	return value
}

func integrationClosed(t *testing.T, m *Manager, ctx context.Context, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		apps := integrationAction(t, m, ctx, Request{Action: "list"}).([]Instance)
		found := false
		for _, app := range apps {
			if app.ID == id {
				found = true
			}
		}
		if !found {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	if value, err := m.Do(ctx, "audit", Request{Action: "windows", App: id}); err == nil {
		t.Logf("remaining desktop windows: %+v", value)
	}
	t.Fatal("closed app remains registered:", id)
}

func TestIntegrationStandalone(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture}).(Instance)
	const text = "Zażółć — 世界"
	flow := integrationAction(t, m, ctx, Request{Action: "flow", App: app.ID, Steps: []Request{
		{Action: "fill", Target: "id:editor", Text: text},
		{Action: "invoke", Target: "id:apply"},
		{Action: "expect", Target: "id:status", Text: "Applied: " + text},
	}}).(map[string]any)
	if flow["status"] != "complete" {
		t.Fatalf("flow: %+v", flow)
	}
	if _, err := m.Do(ctx, "audit", Request{Action: "fill", App: app.ID, Target: "id:readonly", Text: "changed"}); err == nil {
		t.Fatal("read-only control accepted a fill")
	}
	controls := integrationAction(t, m, ctx, Request{Action: "inspect", App: app.ID}).(map[string]any)["elements"].([]UIElement)
	for _, control := range controls {
		if control.ID == "readonly" && !control.ReadOnly {
			t.Fatal("read-only control was not labelled")
		}
	}
	frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: app.ID, Quality: 100}).(*FrameResult)
	if frame.Data == "" || frame.NativeWidth != 560 || frame.NativeHeight != 360 {
		t.Fatalf("bad frame: %dx%d", frame.NativeWidth, frame.NativeHeight)
	}
	saveIntegrationFrame(t, frame, "standalone")
	source := filepath.Join(t.TempDir(), "input.txt")
	if err := os.WriteFile(source, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	integrationAction(t, m, ctx, Request{Action: "import", App: app.ID, Path: source, Destination: "roundtrip.txt"})
	destination := filepath.Join(t.TempDir(), "output.txt")
	integrationAction(t, m, ctx, Request{Action: "export", App: app.ID, Path: "roundtrip.txt", Destination: destination})
	if raw, err := os.ReadFile(destination); err != nil || string(raw) != text {
		t.Fatalf("file roundtrip: %q %v", raw, err)
	}
	integrationAction(t, m, ctx, Request{Action: "close", App: app.ID})
	integrationClosed(t, m, ctx, app.ID)
}

func TestIntegrationRootSelectorsAndEmptyText(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture}).(Instance)
	for _, target := range []string{"role:Window:App Lab audit", "role:Window:AuditApp"} {
		value, err := m.Do(ctx, "audit", Request{Action: "get", App: app.ID, Target: target})
		if err != nil {
			t.Log(integrationAction(t, m, ctx, Request{Action: "snapshot", App: app.ID, Query: "AuditApp"}))
			t.Fatalf("root selector %s: %v", target, err)
		}
		root := value.(map[string]any)
		if root["name"] != "App Lab audit" {
			t.Fatalf("root selector %s: %+v", target, root)
		}
	}
	for _, text := range []string{"first", "", "Zażółć 世界", strings.Repeat("x", 20000), ""} {
		integrationAction(t, m, ctx, Request{Action: "fill", App: app.ID, Target: "id:editor", Text: text})
		integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: text})
	}
	// A malformed later step must never run an earlier edit.
	_, err := m.Do(ctx, "audit", Request{Action: "flow", App: app.ID, Steps: []Request{
		{Action: "fill", Target: "id:editor", Text: "must not happen"},
		{Action: "invoke", Target: "id:apply", Button: "right"},
	}})
	if err == nil {
		t.Fatal("malformed flow was accepted")
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: ""})
}

func TestIntegrationKeyboardAndDialogs(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture}).(Instance)
	integrationAction(t, m, ctx, Request{Action: "focus", App: app.ID, Target: "id:editor"})
	integrationAction(t, m, ctx, Request{Action: "type", App: app.ID, Text: "before"})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: "before"})
	integrationAction(t, m, ctx, Request{Action: "key", App: app.ID, Key: "Ctrl+A", UserInput: true})
	integrationAction(t, m, ctx, Request{Action: "type", App: app.ID, Text: "after"})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: "after"})
	integrationAction(t, m, ctx, Request{Action: "press", App: app.ID, Target: "id:editor", Key: "Ctrl+A"})
	integrationAction(t, m, ctx, Request{Action: "type", App: app.ID, Text: "agent keyboard"})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: "agent keyboard"})
	integrationAction(t, m, ctx, Request{Action: "scroll", App: app.ID, Key: "horizontal", Delta: 1})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:status", Text: "Horizontal wheel: -120"})
	integrationAction(t, m, ctx, Request{Action: "scroll", App: app.ID, Key: "horizontal", WheelDelta: 120})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:status", Text: "Horizontal wheel: 120"})
	integrationAction(t, m, ctx, Request{Action: "stroke", App: app.ID, Points: [][]float64{{450, 140}, {500, 160}}})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:status", Text: "Stroke: 60,30"})
	integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "id:modal"})
	integrationAction(t, m, ctx, Request{Action: "wait", App: app.ID, ElementID: "OK", TimeoutMs: 5000})
	frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: app.ID}).(*FrameResult)
	if frame.Surface == app.HWND {
		t.Fatal("modal capture used the disabled root surface")
	}
	integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "role:Button:OK"})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:editor", Text: "agent keyboard"})
}

func TestIntegrationDesktopSaveDialog(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	desktop := integrationAction(t, m, ctx, Request{Action: "desktop", Name: "Protected desktop"}).(Instance)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Desktop: desktop.ID, Path: fixture}).(Instance)
	integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "id:protect", Via: "input"})
	integrationAction(t, m, ctx, Request{Action: "close", App: desktop.ID})
	integrationAction(t, m, ctx, Request{Action: "wait", App: app.ID, ElementID: "Cancel", TimeoutMs: 5000})
	integrationAction(t, m, ctx, Request{Action: "expect", App: desktop.ID, Target: "role:Button:Cancel", Property: "enabled", Text: "true"})
	frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: desktop.ID, Quality: 100}).(*FrameResult)
	saveIntegrationFrame(t, frame, "desktop-save-dialog")
	integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "role:Button:Cancel"})
	integrationAction(t, m, ctx, Request{Action: "cancel-close", App: desktop.ID})
	if !isWindowAlive(nativeHandle(desktop.HWND), desktop.PID) || !isWindowAlive(nativeHandle(app.HWND), app.PID) {
		t.Fatal("cancelled save dialog lost owned windows")
	}
}

func TestIntegrationDesktopKeepsHiddenOwnerDialog(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	desktop := integrationAction(t, m, ctx, Request{Action: "desktop"}).(Instance)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture, Desktop: desktop.ID}).(Instance)
	integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "id:hiddenModal"})
	integrationAction(t, m, ctx, Request{Action: "wait", App: app.ID, ElementID: "Cancel", TimeoutMs: 5000})
	visible, _, _ := procIsWindowVisible.Call(app.HWND)
	if visible != 0 {
		t.Fatal("fixture did not hide its main window")
	}
	integrationAction(t, m, ctx, Request{Action: "close", App: desktop.ID})
	integrationAction(t, m, ctx, Request{Action: "expect", App: desktop.ID, Target: "role:Button:Cancel", Property: "enabled", Text: "true"})
	integrationAction(t, m, ctx, Request{Action: "invoke", App: app.ID, Target: "role:Button:Cancel"})
	integrationAction(t, m, ctx, Request{Action: "cancel-close", App: desktop.ID})
}

func TestIntegrationSavedDesktop(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	desktop := integrationAction(t, m, ctx, Request{Action: "desktop", Name: "Audit desktop", Width: 1000, Height: 700}).(Instance)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Desktop: desktop.ID, Path: fixture}).(Instance)
	if app.Desktop != desktop.Desktop || app.SessionID != desktop.SessionID {
		t.Fatal("app not in saved desktop")
	}
	integrationAction(t, m, ctx, Request{Action: "fill", App: app.ID, Target: "id:editor", Text: "retained profile"})
	integrationAction(t, m, ctx, Request{Action: "exec", App: app.ID, Text: "[IO.File]::WriteAllText((Join-Path $env:APPDATA 'audit-profile.txt'), 'profile'); [IO.File]::WriteAllText((Join-Path $env:FEATHER_APP_DATA 'audit-shared.txt'), 'shared')"})
	windows := integrationAction(t, m, ctx, Request{Action: "windows", App: desktop.ID}).(map[string]any)["windows"].([]DesktopWindow)
	if len(windows) != 1 || windows[0].App != app.ID {
		t.Fatalf("windows: %+v", windows)
	}
	integrationAction(t, m, ctx, Request{Action: "window", App: desktop.ID, Handle: app.HWND, Property: "move", X: 40, Y: 50, Width: 600, Height: 420})
	integrationAction(t, m, ctx, Request{Action: "expect", App: desktop.ID, Target: "role:Button:App Lab audit", Property: "name", Text: "App Lab audit", TimeoutMs: 5000})
	frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: desktop.ID, Quality: 100}).(*FrameResult)
	if frame.NativeWidth != 1000 || frame.NativeHeight != 700 || frame.Data == "" {
		t.Fatal("desktop capture dimensions")
	}
	saveIntegrationFrame(t, frame, "saved-desktop")
	integrationAction(t, m, ctx, Request{Action: "resize", App: desktop.ID, Width: 1100, Height: 750})
	for _, instance := range integrationAction(t, m, ctx, Request{Action: "list"}).([]Instance) {
		if instance.ID == desktop.ID && (instance.Width != 1100 || instance.Height != 750) {
			t.Fatalf("resize metadata waits for a frame: %+v", instance)
		}
	}
	integrationAction(t, m, ctx, Request{Action: "close", App: desktop.ID})
	integrationClosed(t, m, ctx, desktop.ID)
	resumed := integrationAction(t, m, ctx, Request{Action: "resume", SessionID: desktop.SessionID}).(map[string]any)
	if problems := resumed["errors"].([]string); len(problems) != 0 {
		t.Fatal(problems)
	}
	apps := resumed["apps"].([]Instance)
	if len(apps) != 1 {
		t.Fatalf("restored apps: %+v", apps)
	}
	output := integrationAction(t, m, ctx, Request{Action: "exec", App: apps[0].ID, Text: "[IO.File]::ReadAllText((Join-Path $env:APPDATA 'audit-profile.txt')); [IO.File]::ReadAllText((Join-Path $env:FEATHER_APP_DATA 'audit-shared.txt'))"}).(map[string]any)
	if output["error"] != nil || !strings.Contains(str(output["output"]), "profile") || !strings.Contains(str(output["output"]), "shared") {
		t.Fatalf("persistent data: %+v", output)
	}
	windowList := integrationAction(t, m, ctx, Request{Action: "windows", App: resumed["instance"].(Instance).ID}).(map[string]any)["windows"].([]DesktopWindow)
	if len(windowList) != 1 || windowList[0].X != 40 || windowList[0].Y != 50 || windowList[0].Width != 600 || windowList[0].Height != 420 {
		t.Fatalf("restored bounds: %+v", windowList)
	}
}

func TestIntegrationChromium(t *testing.T) {
	m, _, ctx := integrationManager(t)
	var executable string
	for _, candidate := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
	} {
		if _, err := os.Stat(candidate); err == nil {
			executable = candidate
			break
		}
	}
	if executable == "" {
		t.Skip("no installed Chromium browser")
	}
	html := `<html><body><input aria-label="Audit browser text" id="entry"><button onclick="document.getElementById('result').innerText='Browser applied: '+document.getElementById('entry').value">Apply browser</button><p id="result" role="status">Browser ready</p></body></html>`
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: executable, Args: []string{"--no-first-run", "--no-default-browser-check", "--disable-features=msEdgeSidebarV2", "data:text/html," + url.PathEscape(html)}, TimeoutMs: 30000}).(Instance)
	if app.Isolation == nil || !app.Isolation.Clipboard {
		t.Fatal("Chromium clipboard compatibility not reported")
	}
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "role:Edit:Audit browser text", Property: "enabled", Text: "true", TimeoutMs: 10000})
	flow := integrationAction(t, m, ctx, Request{Action: "flow", App: app.ID, Steps: []Request{
		{Action: "fill", Target: "role:Edit:Audit browser text", Text: "Chromium works"},
		{Action: "invoke", Target: "role:Button:Apply browser", Via: "input"},
		{Action: "expect", Target: "role:Text:Browser applied: Chromium works", Property: "name", Text: "Browser applied: Chromium works", TimeoutMs: 10000},
	}}).(map[string]any)
	if flow["status"] != "complete" {
		t.Fatalf("Chromium flow: %+v", flow)
	}
	frame := integrationAction(t, m, ctx, Request{Action: "screenshot", App: app.ID, Quality: 100}).(*FrameResult)
	saveIntegrationFrame(t, frame, "chromium")
}

func TestIntegrationDesktopGestures(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	desktop := integrationAction(t, m, ctx, Request{Action: "desktop", Width: 1000, Height: 700}).(Instance)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Desktop: desktop.ID, Path: fixture}).(Instance)
	windows := func() []DesktopWindow {
		return integrationAction(t, m, ctx, Request{Action: "windows", App: desktop.ID}).(map[string]any)["windows"].([]DesktopWindow)
	}
	before := windows()[0]
	x, y := float64(before.X+120), float64(before.Y+16)
	for _, request := range []Request{
		{Action: "pointer", Phase: "down", X: x, Y: y},
		{Action: "pointer", Phase: "move", X: x + 40, Y: y + 30},
		{Action: "pointer", Phase: "up", X: x + 40, Y: y + 30},
	} {
		request.App = desktop.ID
		integrationAction(t, m, ctx, request)
	}
	after := windows()[0]
	if after.X != before.X+40 || after.Y != before.Y+30 {
		t.Fatalf("caption drag did not move window: %+v -> %+v", before, after)
	}
	integrationAction(t, m, ctx, Request{Action: "window", App: desktop.ID, Handle: app.HWND, Property: "minimize"})
	deadline := time.Now().Add(time.Second)
	for !windows()[0].Minimized && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !windows()[0].Minimized {
		t.Fatal("minimize did not affect the owned window")
	}
	integrationAction(t, m, ctx, Request{Action: "window", App: desktop.ID, Handle: app.HWND, Property: "restore"})
	integrationAction(t, m, ctx, Request{Action: "expect", App: app.ID, Target: "id:apply", Property: "enabled", Text: "true"})
}

func TestIntegrationMCP(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	server := appMCP(func(ctx context.Context, req Request) (any, error) { return m.Do(ctx, "audit", req) })
	call := func(arguments any) map[string]any {
		t.Helper()
		raw, err := json.Marshal(arguments)
		if err != nil {
			t.Fatal(err)
		}
		result, err := server.Call(ctx, "app", raw)
		if err != nil || result.IsError {
			t.Fatalf("MCP app call: %+v %v", result, err)
		}
		return result.StructuredContent
	}
	launched := call(map[string]any{"action": "launch", "path": fixture})
	instance := launched["instance"].(map[string]any)
	id := instance["id"].(string)
	if launched["observation"] == nil {
		t.Fatal("MCP launch omitted ready-to-use controls")
	}
	if !strings.Contains(str(launched["observation"].(map[string]any)["text"]), "Audit text") {
		t.Fatal("MCP launch hid the multiline input")
	}
	flow := call(map[string]any{"action": "flow", "app": id, "observe": false, "steps": []map[string]any{
		{"action": "fill", "target": "id:editor", "text": "MCP verified"},
		{"action": "invoke", "target": "id:apply"},
		{"action": "expect", "target": "id:status", "text": "Applied: MCP verified"},
	}})
	if flow["status"] != "complete" {
		t.Fatalf("MCP stopped: %+v", flow)
	}
	result, err := server.Call(ctx, "app", json.RawMessage(`{"action":"screenshot","app":"`+id+`"}`))
	if err != nil || len(result.Content) != 2 || result.Content[1].Type != "image" || result.Content[1].Data == "" {
		t.Fatalf("MCP image: %+v %v", result.StructuredContent, err)
	}
}

func TestIntegrationCLI(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	executable := os.Getenv("FEATHER_APP_CLI")
	if executable == "" {
		t.Skip("set FEATHER_APP_CLI to a freshly built Feather executable")
	}
	cli := func(args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, executable, append([]string{"app"}, args...)...)
		cmd.SysProcAttr = execHideWindow()
		cmd.Env = append(os.Environ(), "FEATHER_APP_URL="+m.URL, "FEATHER_APP_TOKEN="+m.owners["audit"].token)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("CLI %s: %v\n%s", args[0], err, output)
		}
		return output
	}
	var launched struct {
		Instance         Instance `json:"instance"`
		ReadyError       string   `json:"readyError"`
		ObservationError string   `json:"observationError"`
	}
	if err := json.Unmarshal(cli("launch", "--ready", "id:apply", fixture), &launched); err != nil || launched.Instance.ID == "" {
		t.Fatalf("CLI launch: %+v %v", launched, err)
	}
	if launched.ReadyError != "" || launched.ObservationError != "" {
		t.Fatalf("CLI discovery: %+v", launched)
	}
	cli("--app", launched.Instance.ID, "wait", "role:Button:Apply", "--timeout", "2000")
	steps := filepath.Join(t.TempDir(), "flow.json")
	if err := os.WriteFile(steps, []byte(`{"steps":[{"action":"fill","target":"id:editor","text":"CLI verified"},{"action":"invoke","target":"id:apply"},{"action":"expect","target":"id:status","text":"Applied: CLI verified"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var flow map[string]any
	if err := json.Unmarshal(cli("--app", launched.Instance.ID, "flow", steps), &flow); err != nil || flow["status"] != "complete" {
		t.Fatalf("CLI flow: %+v %v", flow, err)
	}
	cli("--app", launched.Instance.ID, "close")
	integrationClosed(t, m, ctx, launched.Instance.ID)
}

func TestIntegrationShutdownAndStoppedProfiles(t *testing.T) {
	m, fixture, ctx := integrationManager(t)
	desktop := integrationAction(t, m, ctx, Request{Action: "desktop"}).(Instance)
	app := integrationAction(t, m, ctx, Request{Action: "launch", Path: fixture, Desktop: desktop.ID}).(Instance)
	integrationAction(t, m, ctx, Request{Action: "exec", App: app.ID, Text: "[IO.File]::WriteAllText((Join-Path $env:APPDATA 'audit.txt'),'retained')"})
	m.Close()
	restarted := NewManager()
	restarted.Register("audit", "Restarted audit")
	defer restarted.Close()
	resumed := integrationAction(t, restarted, ctx, Request{Action: "resume", SessionID: desktop.SessionID}).(map[string]any)
	apps := resumed["apps"].([]Instance)
	if len(apps) != 1 || len(resumed["errors"].([]string)) != 0 {
		t.Fatalf("shutdown did not retain live apps: %+v", resumed)
	}
	integrationAction(t, restarted, ctx, Request{Action: "close", App: apps[0].ID})
	integrationClosed(t, restarted, ctx, apps[0].ID)
	desktop = resumed["instance"].(Instance)
	app = integrationAction(t, restarted, ctx, Request{Action: "launch", Path: fixture, Desktop: desktop.ID}).(Instance)
	output := integrationAction(t, restarted, ctx, Request{Action: "exec", App: app.ID, Text: "[IO.File]::ReadAllText((Join-Path $env:APPDATA 'audit.txt'))"}).(map[string]any)
	if output["error"] != nil || !strings.Contains(str(output["output"]), "retained") {
		t.Fatalf("matching relaunch lost the profile: %+v", output)
	}
	integrationAction(t, restarted, ctx, Request{Action: "close", App: app.ID})
	integrationClosed(t, restarted, ctx, app.ID)
	integrationAction(t, restarted, ctx, Request{Action: "close", App: desktop.ID})
	integrationClosed(t, restarted, ctx, desktop.ID)
	resumed = integrationAction(t, restarted, ctx, Request{Action: "resume", SessionID: desktop.SessionID}).(map[string]any)
	if len(resumed["apps"].([]Instance)) != 0 {
		t.Fatal("resume reopened an explicitly closed app")
	}
}

func TestIntegrationAutosaveFailureRecovers(t *testing.T) {
	m, _, ctx := integrationManager(t)
	desktop := integrationAction(t, m, ctx, Request{Action: "desktop", Name: "Original name"}).(Instance)
	dir, err := savedSessionPath(desktop.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	path, err := windows.UTF16PtrFromString(filepath.Join(dir, "session.json"))
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if handle != 0 {
			windows.CloseHandle(handle)
		}
	}()
	if _, err := m.Do(ctx, "audit", Request{Action: "rename-session", SessionID: desktop.SessionID, Name: "Recovered name"}); err == nil {
		t.Fatal("fixture did not block manifest replacement")
	}
	for _, instance := range m.Instances() {
		if instance.ID == desktop.ID && !strings.HasPrefix(instance.Error, "Session save failed:") {
			t.Fatal("autosave failure was hidden")
		}
	}
	windows.CloseHandle(handle)
	handle = 0
	for _, instance := range m.Instances() {
		if instance.ID == desktop.ID && (instance.Error != "" || instance.Title != "Recovered name") {
			t.Fatalf("autosave did not recover: %+v", instance)
		}
	}
	meta, err := readSavedSession(dir)
	if err != nil || meta.Name != "Recovered name" {
		t.Fatalf("pending rename was not retried: %+v %v", meta, err)
	}
}

func saveIntegrationFrame(t *testing.T, frame *FrameResult, name string) {
	t.Helper()
	dir := os.Getenv("FEATHER_APP_ARTIFACTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	mime, data, _ := strings.Cut(frame.Data, ",")
	ext := ".jpg"
	if strings.Contains(mime, "image/png") {
		ext = ".png"
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+ext)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("frame:", path)
}
