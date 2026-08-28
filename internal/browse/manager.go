package browse

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const Guide = `Feather sidebar browser
Each running agent has its own isolated browser tab. No global browser settings are needed.
Run feather browser --help from your terminal. If feather is not on PATH, use the absolute FEATHER_BROWSER_HELPER executable.
Examples:
  feather browser open https://example.com
  feather browser inspect
  feather browser click "button"
  feather browser type "input" "hello"
  feather browser eval "document.title"
  feather browser screenshot page.png
  feather browser request '{"action":"scroll","y":400}'
The helper uses inherited FEATHER_BROWSER_URL and FEATHER_BROWSER_TOKEN automatically. Never print or share the token. A token controls only this agent's tab and expires when this run ends.
Inspect returns visible text and actionable elements. Selectors are standard CSS. Commands return JSON. Use request for structured coordinates, keys, viewport size and dialogs. Navigation supports HTTP, HTTPS, and about:blank. Browser profiles are temporary; closing the session removes them.
`

type Tab struct {
	Owner  string `json:"owner"`
	Label  string `json:"label"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Error  string `json:"error,omitempty"`
	Open   bool   `json:"open"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}
type owner struct {
	view             atomic.Pointer[Tab]
	mu               sync.Mutex
	token            string
	tab              Tab
	context, session string
	ctx              context.Context
	cancel           context.CancelFunc
}
type Manager struct {
	mu        sync.Mutex
	owners    map[string]*owner
	tokens    map[string]*owner
	chrome    *chrome
	server    *http.Server
	URL       string
	GuidePath string
	initErr   error
	closed    bool
	slots     chan struct{}
}
type Request struct {
	Buttons    int     `json:"buttons,omitempty"`
	Action     string  `json:"action"`
	URL        string  `json:"url,omitempty"`
	Selector   string  `json:"selector,omitempty"`
	Text       string  `json:"text,omitempty"`
	Expression string  `json:"expression,omitempty"`
	Key        string  `json:"key,omitempty"`
	X          float64 `json:"x,omitempty"`
	Y          float64 `json:"y,omitempty"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	Button     string  `json:"button,omitempty"`
	Kind       string  `json:"kind,omitempty"`
	Modifiers  int     `json:"modifiers,omitempty"`
	Accept     bool    `json:"accept,omitempty"`
}

func NewManager() *Manager {
	m := &Manager{owners: map[string]*owner{}, tokens: map[string]*owner{}, slots: make(chan struct{}, 64)}
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		m.initErr = e
		return m
	}
	m.URL = "http://" + ln.Addr().String()
	m.server = &http.Server{Handler: http.HandlerFunc(m.serve), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second}
	go m.server.Serve(ln)
	if dir, e := os.MkdirTemp("", "feather-guide-"); e == nil {
		m.GuidePath = filepath.Join(dir, "BROWSER.md")
		os.WriteFile(m.GuidePath, []byte(Guide), 0o600)
	}
	return m
}
func (m *Manager) Register(id, label string) map[string]string {
	m.Revoke(id)
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	o := &owner{token: hex.EncodeToString(b), tab: Tab{Owner: id, Label: label, Width: 1000, Height: 720}, ctx: ctx, cancel: cancel}
	view := o.tab
	o.view.Store(&view)
	m.mu.Lock()
	m.owners[id] = o
	m.tokens[o.token] = o
	m.mu.Unlock()
	exe, _ := os.Executable()
	return map[string]string{"FEATHER_BROWSER_URL": m.URL, "FEATHER_BROWSER_TOKEN": o.token, "FEATHER_BROWSER_HELPER": exe, "FEATHER_BROWSER_GUIDE": m.GuidePath, "PATH": filepath.Dir(exe) + string(os.PathListSeparator) + os.Getenv("PATH")}
}
func (m *Manager) Revoke(id string) {
	m.mu.Lock()
	o := m.owners[id]
	if o != nil {
		delete(m.tokens, o.token)
		delete(m.owners, id)
		o.cancel()
	}
	c := m.chrome
	m.mu.Unlock()
	if o != nil {
		go func() {
			o.mu.Lock()
			defer o.mu.Unlock()
			if c != nil && o.context != "" {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				c.call(ctx, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": o.context})
			}
		}()
	}
}
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, o := range m.owners {
		o.cancel()
	}
	m.owners = map[string]*owner{}
	m.tokens = map[string]*owner{}
	c := m.chrome
	m.mu.Unlock()
	if m.server != nil {
		m.server.Close()
	}
	if c != nil {
		c.stop()
	}
	if m.GuidePath != "" {
		os.RemoveAll(filepath.Dir(m.GuidePath))
	}
}
func (m *Manager) Tabs() []Tab {
	m.mu.Lock()
	list := make([]*owner, 0, len(m.owners))
	for _, o := range m.owners {
		list = append(list, o)
	}
	m.mu.Unlock()
	tabs := []Tab{}
	for _, o := range list {
		if v := o.view.Load(); v != nil && (v.Open || v.Error != "") {
			tabs = append(tabs, *v)
		}
	}
	sort.Slice(tabs, func(i, j int) bool { return tabs[i].Owner < tabs[j].Owner })
	return tabs
}
func (m *Manager) getChrome() (*chrome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, fmt.Errorf("browser session ended")
	}
	if m.initErr != nil {
		return nil, m.initErr
	}
	if m.chrome == nil {
		c, e := startChrome()
		if e != nil {
			return nil, e
		}
		m.chrome = c
	}
	return m.chrome, nil
}
func (m *Manager) Do(ctx context.Context, id string, r Request) (any, error) {
	m.mu.Lock()
	o := m.owners[id]
	m.mu.Unlock()
	if o == nil {
		return nil, fmt.Errorf("agent run is no longer active")
	}
	return m.perform(ctx, o, r)
}
func (m *Manager) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	select {
	case m.slots <- struct{}{}:
		defer func() { <-m.slots }()
	default:
		http.Error(w, "browser busy", 429)
		return
	}
	if r.Method != "POST" || r.URL.Path != "/action" || r.Header.Get("Origin") != "" || "http://"+r.Host != m.URL {
		http.Error(w, "request rejected", 403)
		return
	}
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	m.mu.Lock()
	o := m.tokens[token]
	m.mu.Unlock()
	if o == nil {
		http.Error(w, "invalid or expired browser credential", 401)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req Request
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(&req); e != nil {
		http.Error(w, "invalid browser request", 400)
		return
	}
	var trailing any
	if d.Decode(&trailing) != io.EOF {
		http.Error(w, "invalid browser request", 400)
		return
	}
	result, e := m.perform(r.Context(), o, req)
	if e != nil {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]any{"error": e.Error()})
		return
	}
	json.NewEncoder(w).Encode(result)
}
func (m *Manager) perform(parent context.Context, o *owner, r Request) (result any, err error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	stop := context.AfterFunc(o.ctx, cancel)
	defer stop()
	for !o.mu.TryLock() {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	defer o.mu.Unlock()
	defer func() { v := o.tab; o.view.Store(&v) }()
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	defer func() {
		if err != nil {
			o.tab.Error = err.Error()
		} else {
			o.tab.Error = ""
		}
	}()
	if r.Action == "frame" && o.session == "" {
		return map[string]bool{"closed": true}, nil
	}
	c, e := m.getChrome()
	if e != nil {
		return nil, e
	}
	call := func(method string, p any) (json.RawMessage, error) { return c.call(ctx, o.session, method, p) }
	if r.Action == "close" {
		if o.context != "" {
			_, err = c.call(ctx, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": o.context})
		}
		o.context = ""
		o.session = ""
		o.tab.Open = false
		return map[string]bool{"closed": true}, err
	}
	if o.session == "" {
		defer func() {
			if o.session == "" && o.context != "" {
				cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				c.call(cleanup, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": o.context})
				o.context = ""
			}
		}()
		createCtx, createCancel := context.WithTimeout(context.Background(), 3*time.Second)
		b, e := c.call(createCtx, "", "Target.createBrowserContext", map[string]any{})
		createCancel()
		if e != nil {
			return nil, e
		}
		var v struct {
			BrowserContextID string `json:"browserContextId"`
		}
		json.Unmarshal(b, &v)
		o.context = v.BrowserContextID
		b, e = c.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "browserContextId": o.context})
		if e != nil {
			return nil, e
		}
		var t struct {
			TargetID string `json:"targetId"`
		}
		json.Unmarshal(b, &t)
		b, e = c.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": t.TargetID, "flatten": true})
		if e != nil {
			return nil, e
		}
		var s struct {
			SessionID string `json:"sessionId"`
		}
		json.Unmarshal(b, &s)
		o.session = s.SessionID
		o.tab.Open = true
		call("Page.enable", map[string]any{})
		call("Emulation.setDeviceMetricsOverride", map[string]any{"width": o.tab.Width, "height": o.tab.Height, "deviceScaleFactor": 1, "mobile": false})
	}
	eval := func(expr string) (any, error) {
		b, e := call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true, "userGesture": true})
		if e != nil {
			return nil, e
		}
		var v struct {
			Result struct {
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"result"`
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		json.Unmarshal(b, &v)
		if len(v.Exception) > 0 {
			return nil, fmt.Errorf("page evaluation failed: %s", v.Result.Description)
		}
		return v.Result.Value, nil
	}
	switch r.Action {
	case "open", "navigate":
		address := r.URL
		if address == "" {
			address = "about:blank"
		}
		u, e := url.Parse(address)
		if e != nil || !(u.Scheme == "http" || u.Scheme == "https" || address == "about:blank") {
			return nil, fmt.Errorf("navigation requires an HTTP or HTTPS URL")
		}
		b, e := call("Page.navigate", map[string]any{"url": address})
		if e != nil {
			return nil, e
		}
		var v struct {
			ErrorText string `json:"errorText"`
		}
		json.Unmarshal(b, &v)
		if v.ErrorText != "" {
			return nil, fmt.Errorf("%s", v.ErrorText)
		}
		o.tab.URL = address
		result = map[string]any{"url": address}
	case "inspect":
		result, err = eval(`({url:location.href,title:document.title,text:document.body?.innerText?.slice(0,50000),elements:[...document.querySelectorAll('a,button,input,textarea,select,[role="button"]')].filter(e=>e.getBoundingClientRect().width>0).slice(0,150).map(e=>({tag:e.tagName,id:e.id,name:e.getAttribute('name'),type:e.getAttribute('type'),text:(e.innerText||e.getAttribute('aria-label')||'').slice(0,200),value:e.value}))})`)
	case "eval":
		result, err = eval(r.Expression)
	case "click", "type":
		selector, _ := json.Marshal(r.Selector)
		expr := `(()=>{let e=document.querySelector(` + string(selector) + `);if(!e)throw Error('Selector not found');e.scrollIntoView({block:'center'});e.focus();let b=e.getBoundingClientRect();return {x:b.x+b.width/2,y:b.y+b.height/2}})()`
		point, e := eval(expr)
		if e != nil {
			return nil, e
		}
		p, ok := point.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("element is unavailable")
		}
		if r.Action == "click" {
			for _, kind := range []string{"mousePressed", "mouseReleased"} {
				_, err = call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": p["x"], "y": p["y"], "button": "left", "clickCount": 1})
				if err != nil {
					return nil, err
				}
			}
		} else {
			_, err = eval(`(()=>{let e=document.querySelector(` + string(selector) + `);if('value' in e){e.select?.()}})()`)
			if err == nil {
				_, err = call("Input.insertText", map[string]any{"text": r.Text})
			}
		}
		result = map[string]bool{"ok": err == nil}
	case "text":
		result, err = call("Input.insertText", map[string]any{"text": r.Text})
	case "key":
		codes := map[string]int{"Enter": 13, "Tab": 9, "Backspace": 8, "Escape": 27, "Delete": 46, "ArrowLeft": 37, "ArrowUp": 38, "ArrowRight": 39, "ArrowDown": 40, "Home": 36, "End": 35, "PageUp": 33, "PageDown": 34}
		if len(r.Key) == 1 {
			codes[r.Key] = int([]rune(strings.ToUpper(r.Key))[0])
		}
		for _, kind := range []string{"keyDown", "keyUp"} {
			p := map[string]any{"type": kind, "key": r.Key, "modifiers": r.Modifiers, "windowsVirtualKeyCode": codes[r.Key]}
			if r.Key == "Enter" && kind == "keyDown" {
				p["text"] = "\r"
			}
			result, err = call("Input.dispatchKeyEvent", p)
			if err != nil {
				return nil, err
			}
		}
	case "pointer":
		kind := r.Kind
		if kind != "mousePressed" && kind != "mouseReleased" && kind != "mouseMoved" {
			return nil, fmt.Errorf("invalid pointer event")
		}
		button := r.Button
		if button == "" {
			button = "left"
		}
		result, err = call("Input.dispatchMouseEvent", map[string]any{"type": kind, "x": r.X, "y": r.Y, "button": button, "clickCount": 1, "modifiers": r.Modifiers, "buttons": r.Buttons})
	case "scroll":
		result, err = call("Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": 1, "y": 1, "deltaX": r.X, "deltaY": r.Y})
	case "resize":
		if r.Width < 200 || r.Width > 2400 || r.Height < 150 || r.Height > 1800 {
			return nil, fmt.Errorf("viewport outside supported range")
		}
		o.tab.Width = r.Width
		o.tab.Height = r.Height
		result, err = call("Emulation.setDeviceMetricsOverride", map[string]any{"width": r.Width, "height": r.Height, "deviceScaleFactor": 1, "mobile": false})
	case "screenshot", "frame":
		result, err = call("Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": false})
	case "reload":
		result, err = call("Page.reload", map[string]any{})
	case "back", "forward":
		b, e := call("Page.getNavigationHistory", map[string]any{})
		if e != nil {
			return nil, e
		}
		var v struct {
			Current int `json:"currentIndex"`
			Entries []struct {
				ID int `json:"id"`
			} `json:"entries"`
		}
		json.Unmarshal(b, &v)
		i := v.Current - 1
		if r.Action == "forward" {
			i = v.Current + 1
		}
		if i < 0 || i >= len(v.Entries) {
			return nil, fmt.Errorf("no history in that direction")
		}
		result, err = call("Page.navigateToHistoryEntry", map[string]any{"entryId": v.Entries[i].ID})
	case "dialog":
		result, err = call("Page.handleJavaScriptDialog", map[string]any{"accept": r.Accept, "promptText": r.Text})
	default:
		return nil, fmt.Errorf("unknown browser action %q", r.Action)
	}
	if err == nil && r.Action != "dialog" {
		metaCtx, metaCancel := context.WithTimeout(ctx, 250*time.Millisecond)
		b, e := c.call(metaCtx, o.session, "Runtime.evaluate", map[string]any{"expression": `({url:location.href,title:document.title})`, "returnByValue": true, "timeout": 200})
		metaCancel()
		if e == nil {
			var meta struct {
				Result struct {
					Value struct {
						URL   string `json:"url"`
						Title string `json:"title"`
					} `json:"value"`
				} `json:"result"`
			}
			if json.Unmarshal(b, &meta) == nil && meta.Result.Value.URL != "" {
				o.tab.URL = meta.Result.Value.URL
				o.tab.Title = meta.Result.Value.Title
			}
		}
	}

	return result, err
}
