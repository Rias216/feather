package apphost

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Rias216/feather/internal/mcp"
)

const desktopMCPInstructions = `Use action:desktop to create an automatically saved private desktop (optional name, width/height; default 1280×800), then launch with desktop:DESKTOP_ID and path. Each app has its own runtime ID for focused controls; omit desktop for a temporary standalone workspace. Desktop screenshot shows every window and snapshot includes their controls. Duplicate selectors require refs or an app ID. windows returns owned handles/app IDs/outer bounds. window with app, observed handle and property:activate|restore|minimize|maximize|snap-left|snap-right|close manages a window; move also uses x,y,width,height. Desktop coordinates include title bars; app coordinates are client-local. Apps share files and script working directories with separate profiles. Desktop sessions share the Windows clipboard.
The desktop Start menu opens Files, Text editor, installed apps or a chosen executable. These launches are tracked and saved like agent launches. The taskbar minimizes/restores apps, has a Show desktop button and right-click window actions. Drag title bars to the left/right edge to snap or top edge to maximize; dragging away restores normal bounds. Untargeted desktop press accepts Alt+Tab/Alt+Shift+Tab, Ctrl+Esc for Start, Win+E for Files, Win+R for the launcher, Win+D for Show desktop, Win+arrows for window layout and Alt+F4 to close the active app/dialog. These commands remain on the private desktop.
Desktop files, profiles, launch configuration and window positions survive close, owner shutdown and Feather restart. sessions lists stable saved IDs; resume with sessionId reopens a stopped desktop and returns new runtime IDs and per-app errors. Never repeat successful restores. Closing an app retains its profile for the next matching launch; explicitly closed apps stay stopped on resume. rename-session uses sessionId and name; delete-session requires sessionId and confirm:true and permanently removes stopped-session data. Save document edits inside the app before stopping. Closing a desktop preserves save dialogs. People can click, type, paste, scroll and drag in the viewer, with zoom/pan, quality and resolution controls. Their preview selection never changes the agent's target.
`

const MCPInstructions = desktopMCPInstructions + `Control Windows apps with the app tool. For a supplied executable, action:launch with path returns the app ID and controls directly; use list when you need to find an existing app. Each connection sees only its owner's apps.
Continue from launch/flow controls without rereading the same state. value="" is an observed empty value; read-only fields are labelled. fill replaces and verifies text. Optional commit:Enter (or Tab) focuses and commits that same field; use it when an app needs a key to apply a setting. For file-path edits, fill with appFile:relative-file instead of text resolves the absolute private app path automatically. Targets must come from observed controls: prefer id:ID or exact role:TYPE:NAME; ref:WORKER:ELEMENT and marks expire when controls change.
Batch a known sequence into action:flow with app and 1–32 steps. Include fills, invokes, readiness guards and the outcome in that batch. A disabled next button can be awaited in the same flow: {action:"expect",target:OBSERVED_SELECTOR,property:"enabled",text:"true",timeoutMs:10000}, then invoke it. invoke uses enabled control bounds; via:native requests its UIA pattern. expect polls value (default), exact name, or enabled. End with a meaningful expect/read if the outcome selector is known; otherwise observe:true returns fresh controls. Set overview:false for status text and document rows. A successful expect skips the extra settling wait. Never invent next-state labels.
Stop when returned evidence proves the requested outcome. Reuse an observed output path directly for export; files is for discovering unknown paths. import returns path (relative) and appPath (absolute, usable in file fields). export returns the saved host path, byte count and SHA-256 of the copied bytes; combine this receipt with UI evidence rather than repeating snapshots/file listings. Report the outcome, saved path and key proof in one to three sentences; skip action recaps and full hash listings. A click alone is not completion proof. screenshot returns pixels directly when needed.
For custom canvases or viewport gestures, snapshot with geometry:true includes native client bounds. screenshot includes native dimensions and the last app-local cursor. Use stroke with points:[[x,y],...] for a complete drag/path; two points make a straight drag. When a brush ignores held synthetic drags because it polls hardware button state, stamp:true uses overlapping native clicks; spacing:4 suits an 8px brush. Choose the app's actual tool/width first. Batch settings and multiple strokes in one flow with observe:false, then take one screenshot to check the result. Coordinates always use native pixels, not resized image pixels. Do not use shell/Python to inspect screenshots; use the image and native control geometry.
Stopped flows include completed/failed/skipped evidence and fresh controls. Actions are never silently retried; a failed write may have happened. Resume only unfinished work. Root-window changes stop subsequent steps.
Launch starts a separate Windows process on a private desktop with regular file/network permissions. New app profiles start fresh; saved desktop profiles are retained on resume and matching relaunch. App Lab is desktop separation, not a filesystem security sandbox. Desktop sessions and standalone Chromium apps share the Windows clipboard for renderer sandbox compatibility; standalone native apps block it. Launch metadata reports isolation.clipboard. Agent credentials are omitted. Child processes remain in owned jobs. import/export copy chosen files without overwriting. Desktop data persists; export standalone work before close because its storage is temporary. package copies selected dependencies into the private workspace. Failed launches never authorize adopting an existing desktop process. Isolated is the only mode. close preserves save dialogs; resolve them through controls or the viewer. Never terminate unrelated processes.`

// One schema avoids repeated discovery of separate tools in clients that lazily
// read every MCP tool definition. All operations still have typed arguments and
// are validated against their own operation schema before reaching an app.
func appCatalog() []mcp.Tool {
	properties := map[string]any{}
	for _, tool := range appTools() {
		for key, value := range tool.InputSchema["properties"].(map[string]any) {
			properties[key] = value
		}
	}
	properties["mode"] = toolEnum("isolated")
	properties["target"] = toolString("An observed control selector (id:ID, role:TYPE:NAME or ref:WORKER:ELEMENT).")
	properties["property"] = toolEnum("value", "name", "enabled", "activate", "restore", "minimize", "maximize", "snap-left", "snap-right", "move", "close")
	properties["path"] = toolString("Executable for launch, selected host source for import, or relative private app path for files/export.")
	properties["destination"] = toolString("Relative private app file for import; explicit host destination file for export.")
	properties["timeoutMs"] = toolInteger("Launch deadline up to 60000 ms; individual UI actions use up to 10000 ms.", 1, 60000)
	properties["action"] = toolEnum("desktop", "sessions", "resume", "rename-session", "delete-session", "windows", "window", "list", "launch", "diagnostics", "snapshot", "flow", "screenshot", "close", "cancel-close", "read", "fill", "invoke", "press", "expect", "focus", "type", "click", "scroll", "move", "pointer", "stroke", "resize", "files", "import", "export")
	return []mcp.Tool{{Name: "app", Description: "Create a whole desktop with action desktop, then launch apps with desktop:ID. windows/window manage its windows; screenshot shows the full workspace. Omit desktop for a standalone app. Control Windows apps in Feather App Lab. launch + path returns ID and controls; continue directly with flow + app + steps. Batch fills, readiness expect, invokes and an outcome expect/read. fill already verifies; value=\"\" means observed empty. Use returned output paths directly for export (receipt includes bytes/SHA-256); avoid redundant reads, snapshots and file listings. snapshot includes status/rows; screenshot returns pixels. A stopped flow returns partial evidence without replay. invoke uses enabled control bounds; via native requests a UIA pattern. Apps use a private desktop and fresh profile with regular Windows file/network permissions. Existing desktop windows cannot be attached.", InputSchema: mcp.Object(properties, "action")}}
}

// MCPManifest records the public interface without connection credentials.
func MCPManifest() []byte {
	raw, _ := json.MarshalIndent(map[string]any{"name": "feather_app", "instructions": MCPInstructions, "tools": appCatalog()}, "", "  ")
	return append(raw, '\n')
}

func appOperation(raw json.RawMessage) (string, json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := mcp.Decode(raw, &fields); err != nil {
		return "", nil, err
	}
	var action string
	if err := json.Unmarshal(fields["action"], &action); err != nil {
		return "", nil, fmt.Errorf("app requires action")
	}
	name := "app_" + action
	switch action {
	case "attach":
		return "", nil, fmt.Errorf("App Lab supports isolated apps only; desktop windows cannot be attached")
	case "desktop", "sessions", "resume", "rename-session", "delete-session", "windows", "window", "list", "launch", "diagnostics", "snapshot", "flow", "screenshot", "files", "import", "export":
		delete(fields, "action")
	case "close", "cancel-close":
		if _, exists := fields["mode"]; exists {
			return "", nil, fmt.Errorf("%s does not accept mode; use action close or cancel-close", action)
		}
		name = "app_close"
		delete(fields, "action")
		fields["mode"], _ = json.Marshal(action)
	default:
		name = "app_action"
	}
	args, err := json.Marshal(fields)
	return name, args, err
}

func toolString(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}
func toolInteger(description string, low, high int) map[string]any {
	return map[string]any{"type": "integer", "description": description, "minimum": low, "maximum": high}
}
func toolEnum(values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values}
}

func appTools() []mcp.Tool {
	app := toolString("App ID returned by list/launch. Omit only when this connection has one intended active app.")
	window := map[string]any{"type": "integer", "description": "Optional window identity from a snapshot; input is rejected if the app replaced this window.", "minimum": 1}
	observation := map[string]any{
		"app": app, "window": window,
		"overview":    map[string]any{"type": "boolean", "description": "Only navigation, buttons and inputs, including disabled controls. Set false to include status text and rows."},
		"query":       toolString("Case-insensitive control text filter."),
		"maxElements": toolInteger("Maximum scanned controls; increase if truncated.", 1, 2000),
		"geometry":    map[string]any{"type": "boolean", "description": "Include bounds=x,y,width,height in native client pixels, even in compact text. Useful to locate custom drawing surfaces and unnamed toolbar buttons without image processing."},
		"capture":     map[string]any{"type": "boolean", "description": "launch/flow/input: return a screenshot in this same response, saving a separate model/tool round trip. With observe:false, a flow can return pixels without scanning the control tree."},
		"landmarks":   map[string]any{"type": "boolean", "description": "With capture:true, include large uniform-color region candidates in native pixels. Geometric hints, not semantic controls."},
	}
	step := map[string]any{
		"commit":   map[string]any{"type": "string", "enum": []string{"Enter", "Tab"}, "description": "fill only: after text is verified, focus this same field and post Enter or Tab to commit its setting. Verify the app outcome after key delivery."},
		"appFile":  toolString("fill only: relative private app filename to put into the observed file-path edit as an absolute path. Use appFile instead of text for Save As/output or imported-file fields; e.g. appFile:art.png. The app's dataDir is resolved automatically and read-back is verified."),
		"stamp":    map[string]any{"type": "boolean", "description": "stroke: use overlapping brush clicks instead of holding a drag. For Paint.NET brushes that poll hardware state. Each click is real app UI input."},
		"spacing":  toolInteger("stamp stroke: distance between brush clicks in native pixels (default 2). For speed use spacing 4 with an 8px brush, or spacing 6 with a 10px brush. Set the app's brush width first.", 1, 16),
		"action":   toolEnum("read", "fill", "invoke", "press", "expect", "focus", "type", "click", "scroll", "move", "stroke"),
		"points":   map[string]any{"type": "array", "minItems": 2, "maxItems": 256, "items": map[string]any{"type": "array", "minItems": 2, "maxItems": 2, "items": map[string]any{"type": "number"}}, "description": "stroke: ordered [x,y] native client pixels. One press, straight segments through every point, then release. Use a two-point stroke for a drag/line. Batch several strokes in one flow."},
		"target":   toolString("Observed id:ID, role:TYPE:NAME, ref:WORKER:ELEMENT, mark or exact name. Required for read/fill/invoke/focus/expect."),
		"text":     toolString("Text to fill/type, or exact expected value/name. For enabled checks use true or false."),
		"key":      toolString("Key or chord for press, e.g. Enter, Tab, Ctrl+S. A target focuses that control first."),
		"property": toolEnum("value", "name", "enabled"), "via": toolEnum("native", "input"),
		"timeoutMs":   toolInteger("Readiness/action deadline in milliseconds.", 1, 10000),
		"x":           map[string]any{"type": "number", "description": "Client X in native pixels from the latest screenshot."},
		"y":           map[string]any{"type": "number", "description": "Client Y in native pixels from the latest screenshot."},
		"coordinates": map[string]any{"type": "boolean", "description": "Set true for coordinate clicks, including at 0,0."},
		"button":      toolEnum("left", "right", "middle"), "clicks": toolInteger("Single or double click.", 1, 2),
		"delta":      toolInteger("Wheel steps, negative for down/right.", -100, 100),
		"wheelDelta": toolInteger("Precision wheel units; 120 per notch, positive up/right.", -12000, 12000),
	}
	action := map[string]any{}
	for k, v := range observation {
		action[k] = v
	}
	for k, v := range step {
		action[k] = v
	}
	action["action"] = toolEnum("read", "fill", "invoke", "press", "expect", "focus", "type", "click", "scroll", "move", "pointer", "stroke", "resize")
	action["phase"] = toolEnum("down", "move", "up", "cancel")
	action["width"], action["height"] = toolInteger("Native client width.", 64, 4096), toolInteger("Native client height.", 64, 4096)
	action["observe"] = map[string]any{"type": "boolean", "description": "Return fresh controls after input (default true; read/expect return their evidence directly)."}
	flow := map[string]any{}
	for k, v := range observation {
		flow[k] = v
	}
	flow["observe"] = map[string]any{"type": "boolean", "description": "Return fresh controls after success (default true). Failures always return controls."}
	flow["steps"] = map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "items": mcp.Object(step, "action")}
	readOnly := map[string]any{"readOnlyHint": true, "openWorldHint": false}
	return []mcp.Tool{
		{Name: "app_sessions", Description: "List saved desktop sessions, including names, stable session IDs, apps and running status. Files and profiles survive close and Feather restart.", InputSchema: mcp.Object(map[string]any{}), Annotations: readOnly},
		{Name: "app_resume", Description: "Resume a stopped saved desktop using its sessionId. Relaunches its apps with retained profiles, shared files and window positions. Returns new runtime app IDs and per-app restore errors; never repeats a successful launch.", InputSchema: mcp.Object(map[string]any{"sessionId": toolString("Stable saved session ID from sessions.")}, "sessionId")},
		{Name: "app_rename-session", Description: "Rename a saved desktop. A running session can only be renamed by its current owner.", InputSchema: mcp.Object(map[string]any{"sessionId": toolString("Saved session ID."), "name": toolString("New session name, 1–120 characters.")}, "sessionId", "name")},
		{Name: "app_delete-session", Description: "Permanently delete a stopped desktop's files and profiles. Refuses running sessions and requires confirm:true.", InputSchema: mcp.Object(map[string]any{"sessionId": toolString("Saved session ID."), "confirm": map[string]any{"type": "boolean"}}, "sessionId", "confirm")},
		{Name: "app_desktop", Description: "Create a persistent private desktop with a taskbar. Launch several apps with desktop:ID; they share files and appear together in its screenshot. Each app also has its own ID and preview. Closing an app leaves the desktop running.", InputSchema: mcp.Object(map[string]any{
			"name":  toolString("Optional saved session name. Files, app profiles and launch configuration survive close and Feather restart."),
			"width": toolInteger("Desktop width, default 1280.", 640, 4096), "height": toolInteger("Desktop height, default 800.", 480, 4096), "capture": observation["capture"],
		})},
		{Name: "app_windows", Description: "List a desktop's owned top-level windows, app IDs and desktop pixel bounds.", InputSchema: mcp.Object(map[string]any{"app": app}, "app"), Annotations: readOnly},
		{Name: "app_window", Description: "Manage one observed window on an owned desktop. close preserves save dialogs; move sets outer desktop bounds.", InputSchema: mcp.Object(map[string]any{
			"app": app, "handle": map[string]any{"type": "integer", "minimum": 1}, "property": toolEnum("activate", "restore", "minimize", "maximize", "snap-left", "snap-right", "move", "close"),
			"x": step["x"], "y": step["y"], "width": toolInteger("Outer width for move.", 100, 4096), "height": toolInteger("Outer height for move.", 100, 4096),
		}, "app", "handle")},
		{Name: "app_files", Description: "List private app data files. Paths stay inside the app's private data directory.", InputSchema: mcp.Object(map[string]any{"app": app, "path": toolString("Relative directory, default root.")}), Annotations: readOnly},
		{Name: "app_import", Description: "Copy one explicitly selected host file into private app data. Existing files are never overwritten. No host directory is shared.", InputSchema: mcp.Object(map[string]any{"app": app, "path": toolString("Selected host source file."), "destination": toolString("Relative app destination; default source filename.")}, "path")},
		{Name: "app_export", Description: "Save one private app file to an explicit host destination. Existing host files are never overwritten.", InputSchema: mcp.Object(map[string]any{"app": app, "path": toolString("Relative private app source file."), "destination": toolString("Explicit host destination file.")}, "path", "destination")},
		{Name: "app_list", Description: "List this agent's App Lab apps and their IDs. No control-tree dumps or other agents' sessions.", InputSchema: mcp.Object(map[string]any{}), Annotations: readOnly},
		{Name: "app_diagnostics", Description: "Read this app's bounded stdout/stderr tail and process status without waiting for UI controls. Use to diagnose failed or stalled startup; never relaunch just to retrieve logs.", InputSchema: mcp.Object(map[string]any{"app": app}), Annotations: readOnly},
		{Name: "app_launch", Description: "Launch a Windows app in App Lab and return its app ID plus ready-to-use controls. Keep the returned app if readiness fails. Do not relaunch it.", InputSchema: mcp.Object(map[string]any{
			"desktop": toolString("Optional owned desktop ID from action:desktop. Apps in that desktop share files; omit for a separate single-app workspace."),
			"path":    toolString("Executable name on PATH or absolute executable path."),
			"args":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"mode":    toolEnum("isolated"), "ready": toolString("Optional observed control selector to wait until enabled before discovery."),
			"package":  toolString("Optional application directory copied into the private writable installation, for executables with adjacent DLLs/resources. Source files and permissions are unchanged."),
			"overview": observation["overview"], "maxElements": observation["maxElements"],
			"capture": observation["capture"], "landmarks": observation["landmarks"],
			"timeoutMs": toolInteger("Launch/readiness deadline in milliseconds, allowing time for package staging.", 1, 60000),
		}, "path")},
		{Name: "app_snapshot", Description: "Read fresh native controls with actionable selectors, text, values and bounds. Includes status/rows by default. Use query or overview to narrow large trees.", InputSchema: mcp.Object(observation), Annotations: readOnly},
		{Name: "app_action", Description: "Perform one native app action. fill verifies read-back; invoke/press return fresh controls by default. For known sequences use app_flow. pointer down/move/up supports drags; resize changes the native client size.", InputSchema: mcp.Object(action, "action")},
		{Name: "app_flow", Description: "Run 1–32 checked UI steps in order on one app. Batch fill, readiness expect, invoke and outcome expect. Stops at the first failure without replay, retaining partial evidence and fresh controls. observe defaults true, overview defaults true.", InputSchema: mcp.Object(flow, "steps")},
		{Name: "app_screenshot", Description: "Return the app preview as an MCP image, with native dimensions for coordinate input. Optional landmarks returns large uniform-color rectangles as coordinate hints, not semantic controls. No file path or separate image-viewer tool needed.", InputSchema: mcp.Object(map[string]any{"app": app, "window": window, "landmarks": map[string]any{"type": "boolean", "description": "Analyze this capture for up to four large uniform-color rectangles in native coordinates. Geometric candidates only: cross-check with the image/control bounds; a region is not necessarily a document or canvas."}, "maxWidth": toolInteger("Image width cap (default 1600, up to 4096); coordinates always use native dimensions.", 320, 4096), "quality": toolInteger("Image quality, default 90; 100 requests lossless PNG. Higher resolution and lossless images use more bytes.", 1, 100)}), Annotations: readOnly},
		{Name: "app_close", Description: "Request graceful close. Save/Discard/Cancel dialogs keep the app managed; resolve them in the app. mode cancel-close clears the notice after cancelling.", InputSchema: mcp.Object(map[string]any{"app": app, "mode": toolEnum("close", "cancel-close")})},
	}
}

type appDo func(context.Context, Request) (any, error)

func appMCP(do appDo) mcp.Server {
	return mcp.Server{Name: "feather-app", Instructions: MCPInstructions, Tools: appCatalog(), Call: func(ctx context.Context, name string, args json.RawMessage) (mcp.Result, error) {
		if name == "app" {
			var err error
			name, args, err = appOperation(args)
			if err != nil {
				return mcp.Result{}, err
			}
		}
		req, err := appToolRequest(name, args)
		if err != nil {
			return mcp.Result{}, err
		}
		value, err := do(ctx, req)
		if err != nil {
			return mcp.Result{}, fmt.Errorf("%s: %w. The action was not retried; inspect current state before repeating input", name, err)
		}
		if req.Action == "pointer" || req.Action == "resize" {
			if req.Observe {
				observation, observeErr := do(ctx, Request{Action: "snapshot", App: req.App, Window: req.Window, Overview: req.Overview, Compact: true})
				value = map[string]any{"result": value, "observation": observation}
				if observeErr != nil {
					value.(map[string]any)["observationError"] = observeErr.Error()
				}
			}
		}
		result, err := appToolResult(name, value)
		if err != nil || !req.Capture {
			return result, err
		}
		var identity struct {
			App      string `json:"app"`
			ID       string `json:"id"`
			Instance struct {
				ID string `json:"id"`
			} `json:"instance"`
		}
		raw, _ := json.Marshal(value)
		_ = json.Unmarshal(raw, &identity)
		id := req.App
		if identity.App != "" {
			id = identity.App
		}
		if identity.Instance.ID != "" {
			id = identity.Instance.ID
		}
		if identity.ID != "" {
			id = identity.ID
		}
		if id == "" {
			result.StructuredContent["captureError"] = "no returned app identity"
			return result, nil
		}
		frame, captureErr := do(ctx, Request{Action: "frame", App: id, Quality: 82, MaxWidth: 1600, Landmarks: req.Landmarks})
		if captureErr != nil {
			result.StructuredContent["captureError"] = captureErr.Error()
			result.Content = append(result.Content, mcp.Content{Type: "text", Text: "Screenshot failed: " + captureErr.Error()})
			return result, nil
		}
		pixels, captureErr := appToolResult("app_screenshot", frame)
		if captureErr != nil {
			return result, captureErr
		}
		result.Content = append(result.Content, pixels.Content...)
		result.StructuredContent["screenshot"] = pixels.StructuredContent
		return result, nil
	}}
}

func appToolRequest(name string, raw json.RawMessage) (Request, error) {
	var schema map[string]any
	for _, tool := range appTools() {
		if tool.Name == name {
			schema = tool.InputSchema
		}
	}
	if schema == nil {
		return Request{}, fmt.Errorf("unknown app tool %q", name)
	}
	if err := mcp.ValidateArguments(raw, schema); err != nil {
		return Request{}, err
	}
	var fields map[string]json.RawMessage
	if err := mcp.Decode(raw, &fields); err != nil {
		return Request{}, err
	}
	properties := schema["properties"].(map[string]any)
	for key := range fields {
		if properties[key] == nil {
			return Request{}, fmt.Errorf("%s does not accept %q", name, key)
		}
	}
	if required, ok := schema["required"].([]string); ok {
		for _, key := range required {
			if fields[key] == nil {
				return Request{}, fmt.Errorf("%s requires %s", name, key)
			}
		}
	}
	req := Request{Overview: true, Observe: true, Compact: true}
	if name == "app_snapshot" {
		req.Overview = false
	}
	if err := mcp.Decode(raw, &req); err != nil {
		return Request{}, err
	}
	if req.MaxElements < 0 || req.MaxElements > 2000 {
		return Request{}, fmt.Errorf("maxElements must be between 1 and 2000")
	}
	switch name {
	case "app_sessions", "app_resume", "app_rename-session", "app_delete-session", "app_desktop", "app_windows", "app_window":
		req.Action = strings.TrimPrefix(name, "app_")
		if name == "app_desktop" {
			req.Observe = false
		}
	case "app_files", "app_import", "app_export":
		req.Action = strings.TrimPrefix(name, "app_")
		if req.Action != "files" && req.Path == "" {
			return Request{}, fmt.Errorf("file source path is required")
		}
		if req.Action == "export" && req.Destination == "" {
			return Request{}, fmt.Errorf("export destination is required")
		}
	case "app_list":
		req.Action = "list"
	case "app_diagnostics":
		req.Action = "diagnostics"
	case "app_launch":
		if strings.TrimSpace(req.Path) == "" {
			return Request{}, fmt.Errorf("path is required")
		}
		if (fields["timeoutMs"] != nil && req.TimeoutMs < 1) || req.TimeoutMs > 60000 {
			return Request{}, fmt.Errorf("launch timeoutMs must be between 1 and 60000")
		}
		req.Action = "launch"
	case "app_snapshot":
		req.Action = "snapshot"
	case "app_screenshot":
		req.Action = "frame"
		if req.Quality == 0 {
			req.Quality = 90
		}
		if req.MaxWidth == 0 {
			req.MaxWidth = 1600
		}
		if req.MaxWidth < 320 || req.MaxWidth > 4096 {
			return Request{}, fmt.Errorf("maxWidth must be between 320 and 4096")
		}
	case "app_close":
		req.Action = req.Mode
		if req.Action == "" {
			req.Action = "close"
		}
		if req.Action != "close" && req.Action != "cancel-close" {
			return Request{}, fmt.Errorf("unsupported close mode")
		}
	case "app_flow":
		req.Action = "flow"
		if err := validateMCPFlow(req); err != nil {
			return Request{}, err
		}
		for i := range req.Steps {
			if req.Steps[i].Action == "invoke" && req.Steps[i].Via == "" {
				req.Steps[i].Via = "input"
			}
		}
	case "app_action":
		if req.Action == "pointer" || req.Action == "resize" {
			if req.Action == "pointer" && req.Phase != "down" && req.Phase != "move" && req.Phase != "up" && req.Phase != "cancel" {
				return Request{}, fmt.Errorf("pointer requires phase down, move, up or cancel")
			}
			if req.Action == "resize" && (req.Width < 64 || req.Width > 4096 || req.Height < 64 || req.Height > 4096) {
				return Request{}, fmt.Errorf("resize requires width and height between 64 and 4096")
			}
			// Do not inspect during an in-progress drag unless requested.
			if req.Action == "pointer" && fields["observe"] == nil {
				req.Observe = false
			}
			break
		}
		step := req
		if step.Action == "invoke" && step.Via == "" {
			step.Via = "input"
		}
		if fields["observe"] == nil && (req.Action == "read" || req.Action == "expect") {
			req.Observe = false
		}
		req.Action, req.Steps = "flow", []Request{step}
		// The input route belongs to the contained click, not the flow envelope.
		req.Via = ""
		req.AppFile = ""
		req.Commit = ""
		if err := validateMCPFlow(req); err != nil {
			return Request{}, err
		}
	}
	return req, nil
}

func validateMCPFlow(req Request) error {
	for i, step := range req.Steps {
		switch step.Action {
		case "read", "fill", "invoke", "press", "expect", "focus", "type", "click", "scroll", "move", "stroke":
		default:
			return fmt.Errorf("step %d: unsupported MCP action %q", i+1, step.Action)
		}
		if step.Action == "invoke" && step.Target == "" {
			return fmt.Errorf("step %d: invoke requires target", i+1)
		}
	}
	return validateFlow(req)
}

func appToolResult(name string, value any) (mcp.Result, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return mcp.Result{}, err
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return mcp.Result{}, err
	}
	if name == "app_screenshot" {
		frame, ok := decoded.(map[string]any)
		if !ok {
			return mcp.Result{}, fmt.Errorf("unexpected screenshot response")
		}
		data, _ := frame["data"].(string)
		mime, encoded, found := strings.Cut(strings.TrimPrefix(data, "data:"), ";base64,")
		if !found || encoded == "" {
			return mcp.Result{}, fmt.Errorf("app returned no screenshot image")
		}
		delete(frame, "data")
		metadata, _ := json.Marshal(frame)
		return mcp.Result{Content: []mcp.Content{{Type: "text", Text: "Screenshot dimensions and native coordinate space: " + string(metadata)}, {Type: "image", MimeType: mime, Data: encoded}}, StructuredContent: frame}, nil
	}
	if list, ok := decoded.([]any); ok {
		for _, item := range list {
			if app, ok := item.(map[string]any); ok {
				compactMCPInstance(app)
			}
		}
		key := "apps"
		if name == "app_sessions" {
			key = "sessions"
		}
		decoded = map[string]any{key: list}
	}
	object, ok := decoded.(map[string]any)
	if !ok {
		object = map[string]any{"result": decoded}
	}
	if object["kind"] == "desktop" {
		compactMCPInstance(object)
	}
	if instance, ok := object["instance"].(map[string]any); ok {
		compactMCPInstance(instance)
	}
	// Keep machine-readable evidence while rendering multiline control trees
	// as actual text, rather than an escaped JSON string inside another string.
	pretty := map[string]any{}
	for k, v := range object {
		pretty[k] = v
	}
	var controls string
	if text, ok := pretty["text"].(string); ok {
		controls = text
		delete(pretty, "text")
	}
	if observation, ok := pretty["observation"].(map[string]any); ok {
		copy := map[string]any{}
		for k, v := range observation {
			if k == "text" {
				controls, _ = v.(string)
			} else {
				copy[k] = v
			}
		}
		pretty["observation"] = copy
	}
	metadata, _ := json.MarshalIndent(pretty, "", "  ")
	text := string(metadata)
	if controls != "" {
		text += "\nControls:\n" + controls
	}
	result := mcp.Text(text)
	result.StructuredContent = object
	result.IsError = object["status"] == "stopped"
	return result, nil
}

func compactMCPInstance(app map[string]any) {
	for _, key := range []string{"owner", "label", "desktop", "elements", "startedAt", "cursor", "marks"} {
		delete(app, key)
	}
}

// MCP is the stdio entry point for any MCP client. It uses only the inherited
// owner connection, never discovery/recovery into another agent's session.
func MCP(input io.Reader, output io.Writer) error {
	endpoint, token := os.Getenv("FEATHER_APP_URL"), os.Getenv("FEATHER_APP_TOKEN")
	if endpoint == "" || token == "" {
		return fmt.Errorf("App Lab MCP has no inherited Feather connection; restart this agent pane in the updated Feather")
	}
	startup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, _, err := postActionContext(startup, endpoint, token, []byte(`{"action":"list"}`)); err != nil {
		return fmt.Errorf("App Lab MCP connection is not active: %w", err)
	}
	server := appMCP(func(ctx context.Context, req Request) (any, error) {
		raw, _ := json.Marshal(req)
		_, body, err := postActionContext(ctx, endpoint, token, raw)
		if err != nil {
			return nil, err
		}
		var result any
		if err := json.Unmarshal(body, &result); err != nil {
			return nil, err
		}
		return result, nil
	})
	return server.ServeStdio(context.Background(), input, output)
}
