package apphost

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const AppHelp = `feather app [--connection FILE] [--app ID] <command>

  Apps
    mcp                    serve native App Lab tools over MCP stdio
    desktop [--name NAME] [--width N] [--height N] create a saved desktop
    sessions               list saved desktops and stable session IDs
    resume SESSION_ID      reopen a saved desktop, profiles, apps and files
    rename-session ID NAME rename a saved desktop
    delete-session ID --confirm permanently delete a stopped saved desktop
    windows                list an owned desktop's windows and app IDs
    window HWND [activate|restore|minimize|maximize|snap-left|snap-right|close]
                          manage a desktop window
    launch [--package DIR] [--overview] [--ready TARGET] [--text] PATH [ARGS...]
                          start in App Lab; --overview waits for compact controls
                          --desktop ID opens the app in a shared desktop
    list [--full]          list apps; --full includes cached control trees
    connections            list saved endpoint paths without credentials
    diagnostics            read bounded app output and process status
    select ID              make an instance active
    close [ID]             close an app instance
    cancel-close [ID]      clear the closing notice after cancelling in the app
    force-close --confirm [ID] terminate an owned app, discarding unsaved work

  Native UI Automation (no vision / coordinate guessing)
    flow [--text] [FILE]  run checked steps; --text prints compact evidence/controls
    expect TARGET TEXT    wait up to 1.5s for exact text; reads only
    snapshot [--overview] [--find TEXT] [--interactive] [--max N] [--screenshot FILE] [--json]
                          compact text controls; optionally save pixels too
    inspect [--max N]      bounded native tree with refs, capabilities and values
    request [JSON]        structured action JSON (or read JSON from stdin)
    annotate               number operable controls on the app
    get MARK|HWND|NAME     read a control's current value/text
    wait NAME [--timeout]  block until a control/window appears (default 15s)
    focus MARK|HWND|NAME   move focus to a control
    click MARK|HWND|NAME   click or invoke a control natively
    click X Y              click client coordinates
    move X Y               move mouse cursor to client coordinates
    type MARK|HWND|NAME T  set text into an edit control or input field
    type TEXT              type at the focused control
    key KEY [MARK|HWND]    send a hotkey (Enter, Esc, Tab, F5, Ctrl+S)
    scroll [DIR] [STEPS]   scroll the app (up/down/left/right, default down 3)

  Target: ref:WORKER:ELEMENT, mark, hwnd:N, id:NAME_OR_ID, or exact name/id
  Aliases: read=get, fill/set=type, invoke=click, press=key
  JSON actions accept target with the same target syntax.
  role:Text:LABEL narrows duplicate names; click TARGET --via input uses live bounds.
  Click flags for coordinates: --button left|right|middle --clicks N --double

  Scripting & headless bridge
    exec [--shell SH] CMD  run a script (sh = powershell|pwsh|cmd)
    files [DIR]           list private app files (relative to app data)
    import HOST [APP]     copy a file into private app data; no overwrite
    export APP HOST       save one app file to an explicit host path; no overwrite
    screenshot [FILE]      capture the application window frame to a file

  Child sessions (Windows isolation)
    session-status         check Windows child session status
    session-enable         legacy standalone admin command (no app connection)

  guide                    display the complete guide

  App Lab is an isolated-only workspace. The sidebar supports click/type/zoom;
  agents open apps, control them and exchange files through these commands.
`

// parseTarget converts a positional target token into a handle, mark, or
// element id. A bare integer is a mark; "hwnd:12345" or a large integer is a
// window handle; anything else is an element name/id.
func parseTarget(req *Request, tok string) {
	req.Target, req.targetSpecified = tok, true
	if parts := strings.SplitN(tok, ":", 3); len(parts) == 3 && parts[0] == "role" {
		req.Role, req.ElementID = parts[1], parts[2]
		return
	}
	// Escape numeric AutomationIds (and names beginning with reserved prefixes).
	if strings.HasPrefix(tok, "id:") {
		req.ElementID = strings.TrimPrefix(tok, "id:")
		return
	}
	if strings.HasPrefix(tok, "ref:") {
		req.Ref = tok
		return
	}
	if len(tok) > 5 && strings.EqualFold(tok[:5], "hwnd:") {
		if h, err := strconv.ParseUint(tok[5:], 10, 64); err == nil {
			req.Handle = uintptr(h)
			return
		}
	}
	if n, err := strconv.ParseUint(tok, 10, 64); err == nil && n > 65535 {
		// Large bare numbers are almost certainly HWNDs, not marks.
		req.Handle = uintptr(n)
		return
	}
	if n, err := strconv.Atoi(tok); err == nil && n > 0 {
		req.Mark = n
		return
	}
	req.ElementID = tok
}

// parseClickFlags reads trailing --button/--clicks/--double/--right flags.
func parseClickFlags(req *Request, flags []string) error {
	for i := 0; i < len(flags); i++ {
		switch flags[i] {
		case "--button", "-b":
			if i+1 >= len(flags) {
				return fmt.Errorf("%s requires left, right or middle", flags[i])
			}
			req.Button = flags[i+1]
			i++
		case "--via":
			if i+1 >= len(flags) {
				return fmt.Errorf("--via requires native or input")
			}
			req.Via = flags[i+1]
			i++
		case "--clicks", "-c":
			if i+1 >= len(flags) {
				return fmt.Errorf("%s requires 1 or 2", flags[i])
			}
			n, err := strconv.Atoi(flags[i+1])
			if err != nil || n < 1 || n > 2 {
				return fmt.Errorf("clicks must be 1 or 2")
			}
			req.Clicks = n
			i++
		case "--double", "--dbl":
			req.Clicks = 2
		case "--right":
			req.Button = "right"
		case "--middle":
			req.Button = "middle"
		default:
			return fmt.Errorf("unknown click option %q", flags[i])
		}
	}
	return nil
}
func CLI(args []string) error {
	if len(args) == 1 && args[0] == "mcp" {
		return MCP(os.Stdin, os.Stdout)
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(AppHelp)
		return nil
	}
	if args[0] == "guide" {
		fmt.Print(Guide)
		return nil
	}
	if args[0] == "connections" {
		var connections []map[string]string
		for _, c := range LoadConnections() {
			connections = append(connections, map[string]string{"path": c.Path, "url": c.URL})
		}
		raw, _ := json.Marshal(connections)
		return printResponse(raw)
	}

	req := Request{}
	var connectionPath string
	for len(args) >= 2 && (args[0] == "--app" || args[0] == "-a" || args[0] == "--connection") {
		if args[0] == "--connection" {
			connectionPath = args[1]
		} else {
			req.App = args[1]
		}
		args = args[2:]
	}
	if len(args) == 0 {
		return fmt.Errorf("--app needs a command after it; run feather app --help")
	}
	// Help is local, even with a selected app/connection. Never launch a flag.
	if args[0] == "--help" || args[0] == "-h" || len(args) == 2 && (args[1] == "--help" || args[1] == "-h") {
		fmt.Print(AppHelp)
		return nil
	}

	req.Action = args[0]
	command := req.Action
	req = normalizeRequest(req)
	snapshotJSON := false
	textResponse := false
	fullList := false
	arg := func(i int) string {
		if len(args) > i {
			return args[i]
		}
		return ""
	}

	switch req.Action {
	case "desktop":
		for i := 1; i < len(args); i += 2 {
			if i+1 >= len(args) || (args[i] != "--width" && args[i] != "--height" && args[i] != "--name") {
				return fmt.Errorf("desktop accepts --name NAME, --width N and --height N")
			}
			if args[i] == "--name" {
				req.Name = args[i+1]
				continue
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil {
				return err
			}
			if args[i] == "--width" {
				req.Width = n
			} else {
				req.Height = n
			}
		}
	case "sessions":
		if len(args) != 1 {
			return fmt.Errorf("sessions accepts no arguments")
		}
	case "resume":
		if len(args) != 2 {
			return fmt.Errorf("resume requires a saved session ID")
		}
		req.SessionID = args[1]
	case "rename-session":
		if len(args) != 3 {
			return fmt.Errorf("rename-session requires a saved session ID and name")
		}
		req.SessionID, req.Name = args[1], args[2]
	case "delete-session":
		if len(args) != 3 || args[2] != "--confirm" {
			return fmt.Errorf("delete-session requires ID --confirm")
		}
		req.SessionID, req.Confirm = args[1], true
	case "windows":
		if len(args) != 1 {
			return fmt.Errorf("windows accepts no positional arguments; use --app DESKTOP_ID")
		}
	case "window":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("window requires HWND and optional activate|restore|minimize|maximize|snap-left|snap-right|close")
		}
		h, err := strconv.ParseUint(strings.TrimPrefix(args[1], "hwnd:"), 10, 64)
		if err != nil || h == 0 {
			return fmt.Errorf("window requires an observed numeric HWND")
		}
		req.Handle, req.Property = uintptr(h), arg(2)
	case "files":
		if len(args) > 2 {
			return fmt.Errorf("files accepts one relative app directory")
		}
		req.Path = arg(1)
	case "import", "export":
		if len(args) < 2 || len(args) > 3 || req.Action == "export" && len(args) != 3 {
			return fmt.Errorf("use import HOST [APP], or export APP HOST")
		}
		req.Path, req.Destination = args[1], arg(2)
		var err error
		if req.Action == "import" {
			req.Path, err = filepath.Abs(req.Path)
		} else {
			req.Destination, err = filepath.Abs(req.Destination)
		}
		if err != nil {
			return err
		}
	case "flow":
		if len(args) > 1 && args[1] == "--text" {
			textResponse = true
			args = append([]string{args[0]}, args[2:]...)
		}
		if len(args) > 2 {
			return fmt.Errorf("flow accepts one JSON file or stdin")
		}
		var raw []byte
		var err error
		if len(args) == 2 {
			raw, err = os.ReadFile(args[1])
		} else {
			raw, err = io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		}
		if err != nil {
			return err
		}
		raw = bytes.TrimSpace(raw)
		selectedApp := req.App
		if len(raw) > 0 && raw[0] == '[' {
			err = json.Unmarshal(raw, &req.Steps)
		} else {
			err = json.Unmarshal(raw, &req)
		}
		if err != nil {
			return fmt.Errorf("invalid flow JSON: %w", err)
		}
		req.Action = "flow"
		if req.App == "" {
			req.App = selectedApp
		}
		if err := validateFlow(req); err != nil {
			return err
		}
	case "expect":
		if len(args) != 3 {
			return fmt.Errorf("expect requires TARGET TEXT (quote text with spaces)")
		}
		parseTarget(&req, args[1])
		req.Text = args[2]
	case "snapshot":
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "--json":
				snapshotJSON = true
			case "--text":
				snapshotJSON = false
			case "--interactive":
				req.Interactive = true
			case "--overview":
				req.Overview = true
			case "--find", "--max", "--screenshot":
				flag := args[i]
				if i+1 >= len(args) {
					return fmt.Errorf("%s requires a value", flag)
				}
				i++
				switch flag {
				case "--find":
					req.Query = args[i]
				case "--screenshot":
					req.Path = args[i]
				case "--max":
					var err error
					req.MaxElements, err = strconv.Atoi(args[i])
					if err != nil || req.MaxElements < 1 || req.MaxElements > 2000 {
						return fmt.Errorf("--max must be between 1 and 2000")
					}
				}
			default:
				return fmt.Errorf("unknown snapshot option %q", args[i])
			}
		}
	case "launch":
		for len(args) > 1 && strings.HasPrefix(args[1], "--") {
			switch args[1] {
			case "--desktop":
				if len(args) < 3 || args[2] == "" {
					return fmt.Errorf("launch --desktop requires a desktop ID")
				}
				req.Desktop = args[2]
				args = append([]string{args[0]}, args[3:]...)
			case "--mode":
				if len(args) < 3 {
					return fmt.Errorf("launch --mode accepts isolated only")
				}
				req.Mode = args[2]
				args = append([]string{args[0]}, args[3:]...)
			case "--package":
				if len(args) < 3 || args[2] == "" {
					return fmt.Errorf("launch --package requires an application directory")
				}
				folder, err := filepath.Abs(args[2])
				if err != nil {
					return err
				}
				req.Package = folder
				args = append([]string{args[0]}, args[3:]...)
			case "--overview":
				req.Observe, req.Overview = true, true
				args = append([]string{args[0]}, args[2:]...)
			case "--text":
				textResponse, req.Observe, req.Overview = true, true, true
				args = append([]string{args[0]}, args[2:]...)
			case "--ready":
				if len(args) < 3 || args[2] == "" {
					return fmt.Errorf("launch --ready requires a known control target")
				}
				req.Ready, req.Observe, req.Overview = args[2], true, true
				args = append([]string{args[0]}, args[3:]...)
			default:
				return fmt.Errorf("unknown launch option %q; app arguments go after PATH", args[1])
			}
		}
		if len(args) < 2 {
			return fmt.Errorf("launch requires executable path")
		}
		if req.Mode != "" && req.Mode != "isolated" {
			return fmt.Errorf("App Lab supports isolated launches only")
		}
		req.Path = args[1]
		if req.Package == "" && strings.ContainsAny(req.Path, `/\`) {
			path, err := filepath.Abs(req.Path)
			if err != nil {
				return err
			}
			req.Path = path
		}
		if len(args) > 2 {
			req.Args = args[2:]
		}
	case "attach":
		if len(args) < 2 {
			return fmt.Errorf("attach requires target title or PID")
		}
		req.Target = args[1]
	case "list":
		if len(args) == 2 && args[1] == "--full" {
			fullList = true
		} else if len(args) != 1 {
			return fmt.Errorf("list accepts --full to include cached control trees")
		}
	case "diagnostics":
		if len(args) != 1 {
			return fmt.Errorf("diagnostics accepts no positional arguments; select an app with --app")
		}
	case "unannotate", "guide":
	case "select":
		if len(args) < 2 && req.App == "" {
			return fmt.Errorf("select requires app ID")
		}
		if len(args) >= 2 {
			req.App = args[1]
		}
	case "close", "detach", "cancel-close":
		if len(args) >= 2 {
			req.App = args[1]
		}
	case "force-close":
		for _, argument := range args[1:] {
			if argument == "--confirm" {
				req.Confirm = true
			} else if req.App == "" {
				req.App = argument
			} else {
				return fmt.Errorf("force-close accepts --confirm and one app ID")
			}
		}
		if !req.Confirm {
			return fmt.Errorf("force-close requires --confirm; unsaved changes can be lost")
		}
	case "inspect", "annotate":
		if len(args) == 3 && args[1] == "--max" {
			var err error
			req.MaxElements, err = strconv.Atoi(args[2])
			if err != nil || req.MaxElements < 1 || req.MaxElements > 2000 {
				return fmt.Errorf("--max must be between 1 and 2000")
			}
		} else if len(args) != 1 {
			return fmt.Errorf("inspect accepts --max N")
		}
	case "request":
		selectedApp := req.App
		var raw []byte
		var err error
		if len(args) == 1 {
			raw, err = io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		} else {
			raw = []byte(args[1])
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &req); err != nil {
			return fmt.Errorf("invalid app request: %w", err)
		}
		if req.App == "" {
			req.App = selectedApp
		}
	case "session-status":
		if os.Getenv("FEATHER_APP_URL") == "" {
			status := GetChildSessionStatus()
			raw, _ := json.MarshalIndent(status, "", "  ")
			fmt.Println(string(raw))
			return nil
		}
	case "session-enable":
		if os.Getenv("FEATHER_APP_URL") == "" {
			res, err := EnableChildSessions()
			if err != nil {
				return err
			}
			raw, _ := json.MarshalIndent(res, "", "  ")
			fmt.Println(string(raw))
			return nil
		}
	case "move":
		if len(args) != 3 {
			return fmt.Errorf("move requires x y coordinates")
		}
		x, ex := strconv.ParseFloat(args[1], 64)
		y, ey := strconv.ParseFloat(args[2], 64)
		if ex != nil || ey != nil {
			return fmt.Errorf("move coordinates must be numbers")
		}
		req.X = x
		req.Y = y
		req.Coordinates = true
	case "click":
		if len(args) < 2 {
			return fmt.Errorf("click requires mark, handle, element name, ID, or x y coordinates")
		}
		if len(args) >= 3 {
			if x, ex := strconv.ParseFloat(args[1], 64); ex == nil {
				if y, ey := strconv.ParseFloat(args[2], 64); ey == nil {
					req.X = x
					req.Y = y
					req.Coordinates = true
					if err := parseClickFlags(&req, args[3:]); err != nil {
						return err
					}
					break
				}
			}
		}
		parseTarget(&req, args[1])
		if err := parseClickFlags(&req, args[2:]); err != nil {
			return err
		}
	case "type":
		if len(args) < 2 {
			return fmt.Errorf("type requires text")
		}
		if len(args) == 2 {
			req.Text = args[1]
		} else {
			parseTarget(&req, arg(1))
			req.Text = strings.Join(args[2:], " ")
		}
	case "get":
		if len(args) != 2 {
			return fmt.Errorf("get requires mark, handle, or element name")
		}
		parseTarget(&req, args[1])
	case "focus":
		if len(args) >= 2 {
			parseTarget(&req, args[1])
		}
	case "wait":
		var target []string
		for i := 1; i < len(args); i++ {
			if args[i] == "--timeout" || args[i] == "-t" {
				if i+1 >= len(args) {
					return fmt.Errorf("--timeout requires milliseconds between 1 and 120000")
				}
				n, err := strconv.Atoi(args[i+1])
				if err != nil || n < 1 || n > 120000 {
					return fmt.Errorf("--timeout must be between 1 and 120000")
				}
				req.TimeoutMs = n
				i++
			} else if strings.HasPrefix(args[i], "--") {
				return fmt.Errorf("unknown wait option %q", args[i])
			} else {
				target = append(target, args[i])
			}
		}
		if len(target) > 0 {
			parseTarget(&req, strings.Join(target, " "))
		}
	case "scroll":
		if len(args) > 3 {
			return fmt.Errorf("scroll accepts up|down|left|right and 1–100 steps")
		}
		dir, steps := "down", 3
		if len(args) >= 2 {
			dir = strings.ToLower(args[1])
		}
		if len(args) >= 3 {
			n, err := strconv.Atoi(args[2])
			if err != nil || n < 1 || n > 100 {
				return fmt.Errorf("scroll steps must be between 1 and 100")
			}
			steps = n
		}
		switch dir {
		case "up":
			req.Delta = steps
		case "left":
			req.Delta = steps
			req.Key = "horizontal"
		case "right":
			req.Delta = -steps
			req.Key = "horizontal"
		case "down":
			req.Delta = -steps
		default:
			return fmt.Errorf("scroll direction must be up, down, left or right")
		}
	case "key":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("key requires key name")
		}
		req.Key = arg(1)
		if len(args) >= 3 {
			parseTarget(&req, args[2])
		}
	case "exec":
		if len(args) < 2 {
			return fmt.Errorf("exec requires script or command")
		}
		rest := args[1:]
		if len(rest) >= 2 && rest[0] == "--shell" {
			req.Shell = rest[1]
			rest = rest[2:]
		}
		req.Text = strings.Join(rest, " ")
	case "screenshot":
		if len(args) > 2 {
			return fmt.Errorf("screenshot accepts one output path")
		}
		if len(args) >= 2 {
			req.Path = arg(1)
		}
	case "dock":
		if len(args) >= 2 {
			b, err := strconv.ParseBool(arg(1))
			if err != nil {
				return fmt.Errorf("dock needs true or false")
			}
			req.Docked = &b
		}
		if req.Docked == nil || *req.Docked {
			if len(args) != 4 && len(args) != 6 {
				return fmt.Errorf("dock true needs WIDTH HEIGHT [X Y]")
			}
			values := []*int{&req.Width, &req.Height}
			x, y := 0, 0
			if len(args) == 6 {
				values = append(values, &x, &y)
			}
			for i, value := range values {
				var err error
				*value, err = strconv.Atoi(args[i+2])
				if err != nil {
					return fmt.Errorf("dock dimensions and position must be integers")
				}
			}
			if req.Width <= 0 || req.Height <= 0 {
				return fmt.Errorf("dock width and height must be positive")
			}
			req.X, req.Y = float64(x), float64(y)
		} else if len(args) != 2 {
			return fmt.Errorf("use dock false to restore the window")
		}
	default:
		return fmt.Errorf("unknown app command %q; run feather app --help", req.Action)
	}

	// Resolve exports in the caller's directory, not Feather's server cwd.
	if (req.Action == "snapshot" || req.Action == "screenshot" || req.Action == "flow") && req.Path != "" {
		var err error
		req.Path, err = filepath.Abs(req.Path)
		if err != nil {
			return fmt.Errorf("resolve screenshot path: %w", err)
		}
	}
	fill := command == "fill" || command == "set" || req.Action == "fill" || req.Action == "set"
	req = normalizeRequest(req)
	if fill && !hasTarget(req) {
		return fmt.Errorf("fill requires a target; use type to append at focus")
	}
	if err := validateInput(req); err != nil {
		return err
	}
	if err := validateInputRoute(req); err != nil {
		return err
	}
	if err := validateAppFileInput(req); err != nil {
		return err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("invalid app request: %w", err)
	}

	endpoint := os.Getenv("FEATHER_APP_URL")
	token := os.Getenv("FEATHER_APP_TOKEN")
	if connectionPath != "" {
		raw, err := os.ReadFile(connectionPath)
		if err != nil {
			return fmt.Errorf("read selected app connection: %w", err)
		}
		var c Connection
		if json.Unmarshal(raw, &c) != nil || c.URL == "" || c.Token == "" {
			return fmt.Errorf("invalid selected app connection")
		}
		endpoint, token = c.URL, c.Token
	} else if endpoint == "" || token == "" {
		return fmt.Errorf("no inherited app connection; use app connections and explicitly select the intended session with --connection FILE")
	}

	resp, respBytes, err := postAction(endpoint, token, body)
	if err != nil {
		// Delivery may already have happened. Never replay a write or probe
		// another agent's connection with it. The harness must refresh its env.
		if resp == nil || resp.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("%w; if Feather restarted, use app connections and explicitly select the intended session with --connection FILE (the action was not retried)", err)
		}
		return err
	}
	_ = resp
	if req.Action == "flow" {
		print := printResponse
		if textResponse {
			print = printFlowText
		}
		if err := print(respBytes); err != nil {
			return err
		}
		var flow struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(respBytes, &flow); err != nil {
			return err
		}
		if flow.Status == "stopped" {
			return fmt.Errorf("flow stopped; inspect step results before continuing; completed actions were not rolled back")
		}
		return nil
	}
	if req.Action == "launch" && textResponse {
		return printLaunchText(respBytes)
	}
	if req.Action == "list" && !fullList {
		var apps []map[string]any
		decoder := json.NewDecoder(bytes.NewReader(respBytes))
		decoder.UseNumber()
		if err := decoder.Decode(&apps); err != nil {
			return err
		}
		for _, app := range apps {
			delete(app, "elements")
		}
		raw, err := json.Marshal(apps)
		if err != nil {
			return err
		}
		return printResponse(raw)
	}
	if req.Action == "snapshot" && args[0] != "request" && !snapshotJSON {
		return printSnapshot(respBytes)
	}
	return printResponse(respBytes)
}

func printFlowText(raw []byte) error {
	var result map[string]json.RawMessage
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	fmt.Printf("Flow %s | app %s | completed %s | remaining %s | %s ms\n", result["status"], result["app"], result["completed"], result["remaining"], result["elapsedMs"])
	var steps []map[string]json.RawMessage
	if err := json.Unmarshal(result["steps"], &steps); err != nil {
		return err
	}
	for _, step := range steps {
		fmt.Printf("Step %s %s | %s | %s ms", step["step"], step["action"], step["outcome"], step["elapsedMs"])
		for _, key := range []string{"result", "error"} {
			if value := step[key]; len(value) > 0 {
				fmt.Printf(" | %s=%s", key, value)
			}
		}
		fmt.Println()
	}
	if value := result["observationError"]; len(value) > 0 {
		fmt.Printf("observationError: %s\n", value)
	}
	if observation := result["observation"]; len(observation) > 0 {
		return printSnapshot(observation)
	}
	return nil
}

func printLaunchText(raw []byte) error {
	var result struct {
		Instance         Instance        `json:"instance"`
		Observation      json.RawMessage `json:"observation"`
		Ready            json.RawMessage `json:"ready"`
		ReadyError       string          `json:"readyError"`
		ObservationError string          `json:"observationError"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	fmt.Printf("Launched app %s | %s | %s | window %d\n", result.Instance.ID, result.Instance.Name, result.Instance.Mode, result.Instance.HWND)
	if len(result.Ready) > 0 {
		fmt.Printf("ready: %s\n", result.Ready)
	}
	if result.ReadyError != "" {
		fmt.Printf("readyError: %s\n", result.ReadyError)
	}
	if result.ObservationError != "" {
		fmt.Printf("observationError: %s\n", result.ObservationError)
	}
	if len(result.Observation) > 0 {
		return printSnapshot(result.Observation)
	}
	return nil
}

func printSnapshot(raw []byte) error {
	var result map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber() // HWNDs must stay copyable integers, never scientific notation.
	if err := decoder.Decode(&result); err != nil {
		return err
	}
	fmt.Printf("App %v | window %v | controls %v/%v\n", result["app"], result["window"], result["matched"], result["scanned"])
	if text, ok := result["text"].(string); ok {
		fmt.Print(text)
	}
	if result["truncated"] == true {
		fmt.Println("Tree truncated: increase --max (up to 2000). Search filters only scanned controls.")
	}
	if settled, ok := result["settled"].(bool); ok && !settled {
		fmt.Println("Controls are still changing; use an exact readiness/outcome guard when known.")
	}
	for _, key := range []string{"warnings", "inspectError", "screenshot", "screenshotError"} {
		if value := result[key]; value != nil {
			encoded, _ := json.Marshal(value)
			fmt.Printf("%s: %s\n", key, encoded)
		}
	}
	return nil
}

// postAction sends one request to an apphost endpoint.
func postAction(endpoint, token string, body []byte) (*http.Response, []byte, error) {
	return postActionContext(context.Background(), endpoint, token, body)
}

func postActionContext(ctx context.Context, endpoint, token string, body []byte) (*http.Response, []byte, error) {
	if endpoint == "" || token == "" {
		return nil, nil, fmt.Errorf("no agent app connection; run this helper inside a Feather terminal")
	}

	u, parseErr := url.Parse(endpoint)
	if parseErr != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return nil, nil, fmt.Errorf("invalid local app connection")
	}

	r, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/action", bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")

	timeout := 30 * time.Second
	var request Request
	if json.Unmarshal(body, &request) == nil {
		timeout = appRequestTimeout(request) + time.Second
	}
	if timeout > 125*time.Second {
		timeout = 125 * time.Second
	}
	client := &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	resp, err := client.Do(r)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 96<<20))
	if err != nil {
		return nil, nil, err
	}

	if resp.StatusCode != 200 {
		return resp, respBytes, fmt.Errorf("app: %s", strings.TrimSpace(string(respBytes)))
	}
	return resp, respBytes, nil
}

func printResponse(respBytes []byte) error {
	// Pretty print response
	var out any
	if err := json.Unmarshal(respBytes, &out); err == nil {
		indented, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(indented))
		return nil
	}
	fmt.Println(string(respBytes))
	return nil
}
