package apphost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const AppHelp = `feather app [--connection FILE] [--app ID] <command>

  Apps
    launch [--mode isolated|compatibility] PATH [ARGS...]
                          start in App Lab (private desktop by default)
    attach TITLE|PID       attach to an existing window by title substring or PID
    list                   list managed app instances
    connections            list saved endpoint paths without credentials
    select ID              make an instance active
    close [ID]             close an app instance
    detach [ID]            restore an attached window without closing it

  Native UI Automation (no vision / coordinate guessing)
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

  Target: ref:WORKER:ELEMENT, mark, hwnd:N, or exact name/id
  Click flags for coordinates: --button left|right|middle --clicks N --double

  Scripting & headless bridge
    exec [--shell SH] CMD  run a script (sh = powershell|pwsh|cmd)
    screenshot [FILE]      capture the application window frame to a file

  Docking
    dock true W H [X Y]    dock into a positive-size native rectangle
    dock false            restore the isolated window's original placement

  Child sessions (Windows isolation)
    session-status         check Windows child session status
    session-enable         legacy standalone admin command (no app connection)

  guide                    display the complete guide
`

// parseTarget converts a positional target token into a handle, mark, or
// element id. A bare integer is a mark; "hwnd:12345" or a large integer is a
// window handle; anything else is an element name/id.
func parseTarget(req *Request, tok string) {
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
func parseClickFlags(req *Request, flags []string) {
	for i := 0; i < len(flags); i++ {
		switch flags[i] {
		case "--button", "-b":
			if i+1 < len(flags) {
				req.Button = flags[i+1]
				i++
			}
		case "--clicks", "-c":
			if i+1 < len(flags) {
				if n, err := strconv.Atoi(flags[i+1]); err == nil {
					req.Clicks = n
				}
				i++
			}
		case "--double", "--dbl":
			req.Clicks = 2
		case "--right":
			req.Button = "right"
		case "--middle":
			req.Button = "middle"
		}
	}
}
func CLI(args []string) error {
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

	req.Action = args[0]
	arg := func(i int) string {
		if len(args) > i {
			return args[i]
		}
		return ""
	}

	switch req.Action {
	case "launch":
		if len(args) >= 3 && args[1] == "--mode" {
			req.Mode = args[2]
			args = append([]string{args[0]}, args[3:]...)
		}
		if len(args) < 2 {
			return fmt.Errorf("launch requires executable path")
		}
		if req.Mode != "" && req.Mode != "isolated" && req.Mode != "compatibility" {
			return fmt.Errorf("launch mode must be isolated or compatibility")
		}
		req.Path = args[1]
		if len(args) > 2 {
			req.Args = args[2:]
		}
	case "attach":
		if len(args) < 2 {
			return fmt.Errorf("attach requires target title or PID")
		}
		req.Target = args[1]
	case "list", "unannotate", "guide":
	case "select":
		if len(args) < 2 && req.App == "" {
			return fmt.Errorf("select requires app ID")
		}
		if len(args) >= 2 {
			req.App = args[1]
		}
	case "close", "detach":
		if len(args) >= 2 {
			req.App = args[1]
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
		if len(args) < 3 {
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
					parseClickFlags(&req, args[3:])
					break
				}
			}
		}
		parseTarget(&req, args[1])
		parseClickFlags(&req, args[2:])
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
		if len(args) < 2 {
			return fmt.Errorf("get requires mark, handle, or element name")
		}
		parseTarget(&req, args[1])
	case "focus":
		if len(args) >= 2 {
			parseTarget(&req, args[1])
		}
	case "wait":
		if len(args) >= 2 {
			req.ElementID = strings.Join(args[1:], " ")
		}
		for i := 1; i < len(args); i++ {
			if (args[i] == "--timeout" || args[i] == "-t") && i+1 < len(args) {
				if ms, err := strconv.Atoi(args[i+1]); err == nil {
					req.TimeoutMs = ms
					if req.ElementID == strings.Join(args[1:], " ") {
						req.ElementID = strings.Join(args[1:i], " ")
					}
				}
			}
		}
	case "scroll":
		dir, steps := "down", 3
		if len(args) >= 2 {
			dir = strings.ToLower(args[1])
		}
		if len(args) >= 3 {
			if n, err := strconv.Atoi(args[2]); err == nil {
				steps = n
			}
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
		default:
			req.Delta = -steps
		}
	case "key":
		if len(args) < 2 {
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

	body, _ := json.Marshal(req)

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
		if c, err := recoverConnection(body); err == nil {
			endpoint = c.URL
			token = c.Token
		}
	}

	resp, respBytes, err := postAction(endpoint, token, body)
	if err != nil {
		// Delivery may already have happened. Never replay a write or probe
		// another agent's connection with it. The harness must refresh its env.
		return fmt.Errorf("%w; if Feather restarted, use app connections and explicitly select the intended session with --connection FILE (the action was not retried)", err)
	}
	_ = resp
	return printResponse(respBytes)
}

// postAction sends one request to an apphost endpoint.
func postAction(endpoint, token string, body []byte) (*http.Response, []byte, error) {
	if endpoint == "" || token == "" {
		return nil, nil, fmt.Errorf("no agent app connection; run this helper inside a Feather terminal")
	}

	u, parseErr := url.Parse(endpoint)
	if parseErr != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" {
		return nil, nil, fmt.Errorf("invalid local app connection")
	}

	r, err := http.NewRequest("POST", endpoint+"/action", bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")

	timeout := 30 * time.Second
	var request Request
	if json.Unmarshal(body, &request) == nil && request.Action == "wait" && request.TimeoutMs > 0 {
		timeout = time.Duration(request.TimeoutMs)*time.Millisecond + 2*time.Second
	}
	if timeout > 125*time.Second {
		timeout = 125 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(r)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, nil, err
	}

	if resp.StatusCode != 200 {
		return resp, respBytes, fmt.Errorf("app: %s", strings.TrimSpace(string(respBytes)))
	}
	return resp, respBytes, nil
}

// recoverConnection walks persisted apphost connections and returns the first
// one that answers this request. Connections whose feather has exited are
// removed so later calls fail fast.
func recoverConnection(body []byte) (Connection, error) {
	conns := LoadConnections()
	if len(conns) == 0 {
		return Connection{}, fmt.Errorf("no persisted connections")
	}
	var last error
	for _, c := range conns {
		// Discovery is read-only even when the caller supplied a mutation.
		_, _, err := postAction(c.URL, c.Token, []byte(`{"action":"list"}`))
		if err == nil {
			return c, nil
		}
		last = err
		// A refused dial or 401 means this feather is gone or has revoked
		// the owner; drop the stale file. Anything else (the action itself
		// failing with a 200-turned-error) keeps the connection.
		if strings.Contains(err.Error(), "connectex") || strings.Contains(err.Error(), "connection refused") ||
			strings.Contains(err.Error(), "app: unauthorized") {
			_ = os.Remove(c.Path)
		}
	}
	return Connection{}, last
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
