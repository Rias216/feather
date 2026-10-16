package browse

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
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
Every agent run owns up to eight browser instances, isolated from every other agent and from your own browser.
Run feather browser --help from your terminal. If feather is not on PATH, use the absolute FEATHER_BROWSER_HELPER executable.

Instances
  feather browser new [URL]      start another instance and make it current
  feather browser list           every instance you own, and which is current
  feather browser select t2      point later commands at that instance
  feather browser close [t2]     close one; the rest keep running
  feather browser --tab t2 CMD   run a single command against one instance
A command with no --tab goes to the current instance, and the first command
opens one if you have none.

Marks — the way to operate a page without guessing selectors
  feather browser annotate       number every operable element and draw the numbers on the page
  feather browser click 7        press the seventh of them
  feather browser type 3 hello   type into the third
  feather browser unannotate     take the numbers back off
Marks belong to the page they were taken on. After a navigation, run annotate
again. Selectors still work everywhere a mark does: click "button.primary".

Annotations
  feather browser pick 120 80             inspect an element and its bounds
  feather browser notes                  read this instance's feedback
  feather browser note 120 80 Fix this    add a note at viewport coordinates
  feather browser note-update n1 New text
  feather browser note-delete n1
The sidebar's Annotate button selects elements. The pencil draws rectangles.
Both add notes beside their selection. Ctrl+Enter saves; Escape cancels.
Inspect includes notes with kind, selector, tag, elementText, and rectangle
dimensions when available. Element notes follow their selector through scrolling
and layout changes; missing elements hide their outline. Region and point notes
keep their document coordinates and viewport size. All notes belong to their
original URL and instance, and remain until deleted or the instance closes.
Structured requests can create elements or regions:
  {"action":"note","kind":"element","selector":"#save","text":"Use a clearer label"}
  {"action":"note","kind":"region","x":40,"y":80,"boxWidth":200,"boxHeight":100,"text":"Reduce spacing"}

Everything else
  feather browser open URL | inspect | eval EXPRESSION | screenshot FILE
  feather browser back | forward | reload | key KEY
  feather browser request '{"action":"scroll","y":400}'
  feather browser request '{"action":"resize","width":1000,"height":720}'
  feather browser request '{"action":"dialog","accept":true}'
Inspect returns visible text and actionable elements. Commands return JSON.
Navigation supports HTTP, HTTPS, and about:blank. Profiles are temporary and
go away with the session.
The helper uses inherited FEATHER_BROWSER_URL and FEATHER_BROWSER_TOKEN automatically. Never print or share the token. A token controls only this agent's instances and expires when this run ends.
`

// maxInstances caps how many pages one agent run can hold open at once. Each is
// a browser context of its own, so the ceiling is about memory rather than
// bookkeeping.
const maxInstances = 8

var nextManager atomic.Int64

type Note struct {
	ID          string  `json:"id"`
	Text        string  `json:"text"`
	URL         string  `json:"url"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	Kind        string  `json:"kind,omitempty"`
	BoxWidth    float64 `json:"boxWidth,omitempty"`
	BoxHeight   float64 `json:"boxHeight,omitempty"`
	Selector    string  `json:"selector,omitempty"`
	Tag         string  `json:"tag,omitempty"`
	ElementText string  `json:"elementText,omitempty"`
	Missing     bool    `json:"missing,omitempty"`
}

type Tab struct {
	// ID addresses this instance for the life of the session. Owner says which
	// agent run it belongs to; two instances of the same agent differ by Index.
	ID     string `json:"id"`
	Owner  string `json:"owner"`
	Label  string `json:"label"`
	Index  int    `json:"index"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Error  string `json:"error,omitempty"`
	Open   bool   `json:"open"`
	Active bool   `json:"active"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Marks is how many numbered elements are currently drawn on the page, so
	// the panel can say whether what it is showing is annotated.
	Marks   int     `json:"marks"`
	Notes   []Note  `json:"notes"`
	ScrollX float64 `json:"scrollX"`
	ScrollY float64 `json:"scrollY"`
}

// instance is one page: a browser context, the CDP session attached to it, and
// what the panel needs to draw a chip for it.
type instance struct {
	id               string
	browser          *chrome
	context, session string
	tab              Tab
	nextNote         int
}

// owner is one agent run. It holds every instance that run has opened, and the
// single token that speaks for all of them.
type owner struct {
	view      atomic.Pointer[[]Tab]
	mu        sync.Mutex
	token     string
	id, label string
	instances map[string]*instance
	order     []string
	active    string
	ctx       context.Context
	cancel    context.CancelFunc
}

type Manager struct {
	ID        string
	mu        sync.Mutex
	owners    map[string]*owner
	tokens    map[string]*owner
	chrome    *chrome
	server    *http.Server
	URL       string
	GuidePath string
	initErr   error
	closed    bool
	nextTab   atomic.Int64
	slots     chan struct{}
}

type Request struct {
	Buttons int    `json:"buttons,omitempty"`
	Action  string `json:"action"`
	// Tab addresses one instance. Empty means the current one.
	Tab string `json:"tab,omitempty"`
	// Mark presses or types into a numbered element from the last annotate
	// instead of a selector.
	Mark       int     `json:"mark,omitempty"`
	Note       string  `json:"note,omitempty"`
	URL        string  `json:"url,omitempty"`
	Selector   string  `json:"selector,omitempty"`
	Text       string  `json:"text,omitempty"`
	Expression string  `json:"expression,omitempty"`
	Key        string  `json:"key,omitempty"`
	X          float64 `json:"x,omitempty"`
	Y          float64 `json:"y,omitempty"`
	ScrollX    float64 `json:"scrollX,omitempty"`
	ScrollY    float64 `json:"scrollY,omitempty"`
	Width      int     `json:"width,omitempty"`
	Height     int     `json:"height,omitempty"`
	BoxWidth   float64 `json:"boxWidth,omitempty"`
	BoxHeight  float64 `json:"boxHeight,omitempty"`
	Button     string  `json:"button,omitempty"`
	Kind       string  `json:"kind,omitempty"`
	Modifiers  int     `json:"modifiers,omitempty"`
	Accept     bool    `json:"accept,omitempty"`
}

func NewManager() *Manager {
	m := &Manager{ID: "b" + itoa(int(nextManager.Add(1))), owners: map[string]*owner{}, tokens: map[string]*owner{}, slots: make(chan struct{}, 64)}
	ln, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		m.initErr = e
		return m
	}
	m.URL = "http://" + ln.Addr().String()
	m.server = &http.Server{Handler: http.HandlerFunc(m.serve), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second}
	go m.server.Serve(ln)
	return m
}

// Child panes need the guide only when they register. Defer its filesystem
// work until then so constructing a session does not delay the first window.
// Called with m.mu held.
func (m *Manager) ensureGuide() {
	if m.GuidePath != "" {
		return
	}
	dir, err := os.MkdirTemp("", "feather-guide-")
	if err != nil {
		return
	}
	path := filepath.Join(dir, "BROWSER.md")
	if err := os.WriteFile(path, []byte(Guide), 0o600); err != nil {
		_ = os.Remove(dir)
		return
	}
	m.GuidePath = path
}

func (m *Manager) Register(id, label string) map[string]string {
	m.Revoke(id)
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	o := &owner{token: hex.EncodeToString(b), id: id, label: label, instances: map[string]*instance{}, ctx: ctx, cancel: cancel}
	o.publish()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel()
		return nil
	}
	m.ensureGuide()
	guidePath := m.GuidePath
	m.owners[id] = o
	m.tokens[o.token] = o
	m.mu.Unlock()
	exe, _ := os.Executable()
	return map[string]string{"FEATHER_BROWSER_URL": m.URL, "FEATHER_BROWSER_TOKEN": o.token, "FEATHER_BROWSER_HELPER": exe, "FEATHER_BROWSER_GUIDE": guidePath, "PATH": filepath.Dir(exe) + string(os.PathListSeparator) + os.Getenv("PATH")}
}

// publish snapshots every instance for the panel to read without taking a lock.
func (o *owner) publish() {
	tabs := make([]Tab, 0, len(o.order))
	for i, id := range o.order {
		in := o.instances[id]
		if in == nil {
			continue
		}
		in.tab.Index = i + 1
		in.tab.Active = id == o.active
		tabs = append(tabs, in.tab)
	}
	o.view.Store(&tabs)
}

func (m *Manager) Revoke(id string) {
	m.mu.Lock()
	o := m.owners[id]
	if o != nil {
		delete(m.tokens, o.token)
		delete(m.owners, id)
		o.cancel()
	}
	m.mu.Unlock()
	if o != nil {
		go func() {
			o.mu.Lock()
			defer o.mu.Unlock()
			for _, in := range o.instances {
				c := in.browser
				if c == nil || c.stopped() || in.context == "" {
					continue
				}
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				c.call(ctx, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": in.context})
				cancel()
			}
			o.instances = map[string]*instance{}
			o.order = nil
			o.active = ""
			o.publish()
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
		// Shutdown remains bounded if the operating system cannot reap Chrome.
		select {
		case <-c.exited:
		case <-time.After(3 * time.Second):
		}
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
		v := o.view.Load()
		if v == nil {
			continue
		}
		for _, t := range *v {
			if t.Open || t.Error != "" {
				tabs = append(tabs, t)
			}
		}
	}
	sort.Slice(tabs, func(i, j int) bool {
		if tabs[i].Owner != tabs[j].Owner {
			return tabs[i].Owner < tabs[j].Owner
		}
		return tabs[i].Index < tabs[j].Index
	})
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
	if m.chrome == nil || m.chrome.stopped() {
		c, e := startChrome()
		if e != nil {
			return nil, e
		}
		m.chrome = c
	}
	return m.chrome, nil
}

func (m *Manager) Do(ctx context.Context, id string, r Request) (any, error) {
	return m.do(ctx, id, r, true)
}

// DoInput delivers live sidebar input without an additional metadata round
// trip. Its next preview refreshes titles, scroll positions and note anchors.
// Agent/API requests retain Do's immediate metadata refresh.
func (m *Manager) DoInput(ctx context.Context, id string, r Request) (any, error) {
	switch r.Action {
	case "text", "key", "pointer", "scroll":
		return m.do(ctx, id, r, false)
	default:
		return nil, fmt.Errorf("unsupported live browser input %q", r.Action)
	}
}

func (m *Manager) do(ctx context.Context, id string, r Request, refreshMetadata bool) (any, error) {
	m.mu.Lock()
	o := m.owners[id]
	m.mu.Unlock()
	if o == nil {
		return nil, fmt.Errorf("agent run is no longer active")
	}
	return m.perform(ctx, o, r, refreshMetadata)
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
	result, e := m.perform(r.Context(), o, req, true)
	if e != nil {
		w.WriteHeader(400)
		json.NewEncoder(w).Encode(map[string]any{"error": e.Error()})
		return
	}
	json.NewEncoder(w).Encode(result)
}

// resolve picks the instance a request is aimed at, creating the first one on
// demand so an agent never has to open a tab before using one.
func (m *Manager) resolve(o *owner, r Request) (*instance, error) {
	if r.Tab != "" {
		in := o.instances[r.Tab]
		if in == nil {
			return nil, fmt.Errorf("no instance %q; run feather browser list", r.Tab)
		}
		return in, nil
	}
	if r.Action == "new" || (o.active == "" && r.Action != "list") {
		if len(o.order) >= maxInstances {
			return nil, fmt.Errorf("this agent already has %d browser instances open; close one first", maxInstances)
		}
		id := "t" + itoa(int(m.nextTab.Add(1)))
		in := &instance{id: id, tab: Tab{ID: id, Owner: o.id, Label: o.label, Width: 1000, Height: 720}}
		o.instances[id] = in
		o.order = append(o.order, id)
		o.active = id
		return in, nil
	}
	if in := o.instances[o.active]; in != nil {
		return in, nil
	}
	return nil, fmt.Errorf("no browser instance open")
}

// bindBrowser runs under the owner lock. Compare identities after acquisition:
// the previous process can exit between a liveness check and getChrome.
func (in *instance) bindBrowser(c *chrome, action string) error {
	if in.browser != nil && in.browser != c {
		in.context, in.session = "", ""
		in.tab.Open, in.tab.Marks = false, 0
		if action != "open" && action != "navigate" && action != "new" {
			return fmt.Errorf("browser exited; open the page again before continuing")
		}
	}
	in.browser = c
	return nil
}

func (m *Manager) drop(o *owner, in *instance) {
	delete(o.instances, in.id)
	for i, id := range o.order {
		if id == in.id {
			o.order = append(o.order[:i], o.order[i+1:]...)
			break
		}
	}
	if o.active == in.id {
		o.active = ""
		if len(o.order) > 0 {
			o.active = o.order[len(o.order)-1]
		}
	}
}

func (m *Manager) perform(parent context.Context, o *owner, r Request, refreshMetadata bool) (result any, err error) {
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
	defer o.publish()
	if e := ctx.Err(); e != nil {
		return nil, e
	}

	// Listing is bookkeeping: it must answer even when nothing is open, and it
	// must not be the thing that opens one.
	if r.Action == "list" {
		tabs := make([]Tab, 0, len(o.order))
		for i, id := range o.order {
			in := o.instances[id]
			in.tab.Index = i + 1
			in.tab.Active = id == o.active
			tabs = append(tabs, in.tab)
		}
		return map[string]any{"tabs": tabs, "active": o.active, "count": len(tabs)}, nil
	}

	if r.Action == "frame" && r.Tab == "" && o.active == "" {
		return map[string]bool{"closed": true}, nil
	}
	in, e := m.resolve(o, r)
	if e != nil {
		return nil, e
	}
	if r.Action == "select" {
		o.active = in.id
		return map[string]any{"active": in.id, "url": in.tab.URL, "title": in.tab.Title}, nil
	}
	if r.Action == "notes" {
		return map[string]any{"tab": in.id, "notes": in.tab.Notes}, nil
	}
	if r.Action == "note-update" || r.Action == "note-delete" {
		for i, note := range in.tab.Notes {
			if note.ID != r.Note {
				continue
			}
			notes := append([]Note{}, in.tab.Notes...)
			if r.Action == "note-delete" {
				notes = append(notes[:i], notes[i+1:]...)
			} else {
				if strings.TrimSpace(r.Text) == "" || len(r.Text) > 4000 {
					return nil, fmt.Errorf("note text must contain 1 to 4000 bytes")
				}
				notes[i].Text = strings.TrimSpace(r.Text)
			}
			in.tab.Notes = notes
			return map[string]any{"tab": in.id, "notes": notes}, nil
		}
		return nil, fmt.Errorf("no note %q in this instance", r.Note)
	}

	defer func() {
		if r.Action == "frame" && ctx.Err() == context.Canceled {
			return // An obsolete preview is not an error in the agent's page.
		}
		if err != nil {
			in.tab.Error = err.Error()
		} else {
			in.tab.Error = ""
		}
	}()

	if in.browser != nil && in.browser.stopped() {
		in.context, in.session = "", ""
		in.tab.Open, in.tab.Marks = false, 0
		if r.Action != "frame" && r.Action != "close" && r.Action != "open" && r.Action != "navigate" && r.Action != "new" {
			return nil, fmt.Errorf("browser exited; open the page again before continuing")
		}
	}
	if r.Action == "close" {
		if in.context != "" && in.browser != nil {
			_, err = in.browser.call(ctx, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": in.context})
		}
		in.context, in.session = "", ""
		in.tab.Open = false
		m.drop(o, in)
		return map[string]any{"closed": in.id, "remaining": len(o.order), "active": o.active}, err
	}
	if r.Action == "frame" && in.session == "" {
		return map[string]bool{"closed": true}, nil
	}
	// Existing-page actions stay on the exact process that owns their CDP IDs.
	// Only an explicit open may acquire a replacement after that process exits.
	c := in.browser
	if c == nil || r.Action == "open" || r.Action == "navigate" || r.Action == "new" {
		c, e = m.getChrome()
		if e != nil {
			return nil, e
		}
	}
	if err := in.bindBrowser(c, r.Action); err != nil {
		return nil, err
	}
	requestCall := c.call
	if r.Action == "frame" {
		requestCall = c.callPreview
	}
	call := func(method string, p any) (json.RawMessage, error) { return requestCall(ctx, in.session, method, p) }

	if in.session == "" {
		defer func() {
			if in.session == "" && in.context != "" {
				cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				c.call(cleanup, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": in.context})
				in.context = ""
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
		if err := json.Unmarshal(b, &v); err != nil || v.BrowserContextID == "" {
			return nil, fmt.Errorf("creating browser context: %v", err)
		}
		in.context = v.BrowserContextID
		b, e = c.call(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank", "browserContextId": in.context})
		if e != nil {
			return nil, e
		}
		var t struct {
			TargetID string `json:"targetId"`
		}
		if err := json.Unmarshal(b, &t); err != nil || t.TargetID == "" {
			return nil, fmt.Errorf("creating browser target: %v", err)
		}
		b, e = c.call(ctx, "", "Target.attachToTarget", map[string]any{"targetId": t.TargetID, "flatten": true})
		if e != nil {
			return nil, e
		}
		var s struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(b, &s); err != nil || s.SessionID == "" {
			return nil, fmt.Errorf("attaching to browser target: %v", err)
		}
		in.session = s.SessionID
		in.tab.Open = true
		call("Page.enable", map[string]any{})
		call("Emulation.setDeviceMetricsOverride", map[string]any{"width": in.tab.Width, "height": in.tab.Height, "deviceScaleFactor": 1, "mobile": false})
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
	case "pick":
		if !validPoint(r.X, r.Y, in.tab.Width, in.tab.Height) {
			return nil, fmt.Errorf("selection must be inside the viewport")
		}
		result, err = eval(pickScript(r.X, r.Y, ""))
		if target, ok := result.(map[string]any); ok && r.URL != "" {
			if target["url"] != r.URL || target["width"] != float64(r.Width) || target["height"] != float64(r.Height) || math.Abs(target["scrollX"].(float64)-r.ScrollX) > 1 || math.Abs(target["scrollY"].(float64)-r.ScrollY) > 1 {
				return nil, fmt.Errorf("page changed; select again")
			}
		}
	case "note":
		if strings.TrimSpace(r.Text) == "" || len(r.Text) > 4000 || len(in.tab.Notes) >= 100 {
			return nil, fmt.Errorf("notes require 1 to 4000 bytes of text; limit 100 per instance")
		}
		if !validPoint(r.X, r.Y, in.tab.Width, in.tab.Height) {
			return nil, fmt.Errorf("note coordinates must be inside the viewport")
		}
		if r.Kind != "" && r.Kind != "point" && r.Kind != "element" && r.Kind != "region" {
			return nil, fmt.Errorf("unknown annotation kind")
		}
		if r.Kind == "region" && (!validPoint(r.BoxWidth, r.BoxHeight, in.tab.Width, in.tab.Height) || r.BoxWidth < 2 || r.BoxHeight < 2 || r.X+r.BoxWidth > float64(in.tab.Width)+1 || r.Y+r.BoxHeight > float64(in.tab.Height)+1) {
			return nil, fmt.Errorf("annotation rectangle must fit the viewport")
		}
		v, e := eval(`({url:location.href,x:scrollX,y:scrollY})`)
		if e != nil {
			return nil, e
		}
		page, ok := v.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("page context unavailable")
		}
		address, _ := page["url"].(string)
		if r.URL != "" && (r.URL != address || (r.Kind != "element" && (r.Width != in.tab.Width || r.Height != in.tab.Height))) {
			return nil, fmt.Errorf("page changed; place the note again")
		}
		sx, _ := page["x"].(float64)
		sy, _ := page["y"].(float64)
		if r.URL != "" && r.Kind != "element" && (math.Abs(r.ScrollX-sx) > 1 || math.Abs(r.ScrollY-sy) > 1) {
			return nil, fmt.Errorf("page scrolled; place the note again")
		}
		in.nextNote++
		note := Note{ID: "n" + itoa(in.nextNote), Text: strings.TrimSpace(r.Text), URL: address, X: r.X + sx, Y: r.Y + sy, Width: in.tab.Width, Height: in.tab.Height}
		note.Kind, note.BoxWidth, note.BoxHeight = r.Kind, r.BoxWidth, r.BoxHeight
		if r.Kind == "element" {
			if r.Selector == "" || len(r.Selector) > 2000 {
				return nil, fmt.Errorf("select an element first")
			}
			target, e := eval(pickScript(r.X, r.Y, r.Selector))
			if e != nil {
				return nil, e
			}
			b, _ := json.Marshal(target)
			var selected Note
			if json.Unmarshal(b, &selected) != nil || selected.Selector == "" {
				return nil, fmt.Errorf("element disappeared; select it again")
			}
			note.Selector, note.Tag, note.ElementText = selected.Selector, selected.Tag, selected.ElementText
			note.X, note.Y = selected.X+sx, selected.Y+sy
			note.BoxWidth, note.BoxHeight = selected.BoxWidth, selected.BoxHeight
		}
		in.tab.Notes = append(append([]Note{}, in.tab.Notes...), note)
		result = map[string]any{"tab": in.id, "note": note, "notes": in.tab.Notes}
	case "new":
		// resolve already made it; opening an address is optional.
		if r.URL == "" {
			result = map[string]any{"tab": in.id, "index": len(o.order), "active": true}
			break
		}
		fallthrough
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
		in.tab.URL = address
		in.tab.Marks = 0
		result = map[string]any{"tab": in.id, "url": address}
	case "annotate":
		result, err = eval(markScript)
		if err == nil {
			in.tab.Marks = 0
			if v, ok := result.(map[string]any); ok {
				if n, ok := v["count"].(float64); ok {
					in.tab.Marks = int(n)
				}
			}
		}
	case "unannotate":
		result, err = eval(clearScript)
		if err == nil {
			in.tab.Marks = 0
		}
	case "inspect":
		result, err = eval(`({url:location.href,title:document.title,text:document.body?.innerText?.slice(0,50000),elements:[...document.querySelectorAll('a,button,input,textarea,select,[role="button"]')].filter(e=>e.getBoundingClientRect().width>0).slice(0,150).map(e=>({tag:e.tagName,id:e.id,name:e.getAttribute('name'),type:e.getAttribute('type'),text:(e.innerText||e.getAttribute('aria-label')||'').slice(0,200),value:e.value}))})`)
		if v, ok := result.(map[string]any); ok {
			v["notes"] = in.tab.Notes
			v["tab"] = in.id
		}
	case "eval":
		result, err = eval(r.Expression)
	case "click", "type":
		if r.Action == "type" && r.Text == "" && r.Mark == 0 && r.Selector == "" {
			return nil, fmt.Errorf("type requires a target and text")
		}
		var expr string
		if r.Mark > 0 {
			expr = markPoint(r.Mark, r.Action == "type")
		} else {
			if r.Selector == "" {
				return nil, fmt.Errorf("%s requires a CSS selector or a mark number", r.Action)
			}
			selector, _ := json.Marshal(r.Selector)
			expr = `(()=>{let e=document.querySelector(` + string(selector) + `);if(!e)throw Error('Selector not found');e.scrollIntoView({block:'center'});e.focus();let b=e.getBoundingClientRect();return {x:b.x+b.width/2,y:b.y+b.height/2}})()`
		}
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
			if r.Mark == 0 {
				selector, _ := json.Marshal(r.Selector)
				_, err = eval(`(()=>{let e=document.querySelector(` + string(selector) + `);if('value' in e){e.select?.()}})()`)
			}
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
		in.tab.Width = r.Width
		in.tab.Height = r.Height
		result, err = call("Emulation.setDeviceMetricsOverride", map[string]any{"width": r.Width, "height": r.Height, "deviceScaleFactor": 1, "mobile": false})
	case "screenshot", "frame":
		result, err = call("Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": false})
	case "reload":
		in.tab.Marks = 0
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
		in.tab.Marks = 0
		result, err = call("Page.navigateToHistoryEntry", map[string]any{"entryId": v.Entries[i].ID})
	case "dialog":
		result, err = call("Page.handleJavaScriptDialog", map[string]any{"accept": r.Accept, "promptText": r.Text})
	default:
		return nil, fmt.Errorf("unknown browser action %q", r.Action)
	}

	if refreshMetadata && err == nil && r.Action != "dialog" {
		metaCtx, metaCancel := context.WithTimeout(ctx, 250*time.Millisecond)
		b, e := requestCall(metaCtx, in.session, "Runtime.evaluate", map[string]any{"expression": noteMetadata(in.tab.Notes), "returnByValue": true, "timeout": 200})
		metaCancel()
		if e == nil {
			var meta struct {
				Result struct {
					Value struct {
						URL     string           `json:"url"`
						Title   string           `json:"title"`
						Marks   int              `json:"marks"`
						ScrollX float64          `json:"scrollX"`
						ScrollY float64          `json:"scrollY"`
						Anchors map[string]*Note `json:"anchors"`
					} `json:"value"`
				} `json:"result"`
			}
			if json.Unmarshal(b, &meta) == nil && meta.Result.Value.URL != "" {
				in.tab.URL = meta.Result.Value.URL
				in.tab.Title = meta.Result.Value.Title
				in.tab.Marks = meta.Result.Value.Marks
				in.tab.ScrollX = meta.Result.Value.ScrollX
				in.tab.ScrollY = meta.Result.Value.ScrollY
				if len(meta.Result.Value.Anchors) > 0 {
					notes := append([]Note{}, in.tab.Notes...)
					for i := range notes {
						anchor, found := meta.Result.Value.Anchors[notes[i].ID]
						if !found {
							continue
						}
						notes[i].Missing = anchor == nil
						if anchor != nil {
							notes[i].X, notes[i].Y = anchor.X, anchor.Y
							notes[i].BoxWidth, notes[i].BoxHeight = anchor.BoxWidth, anchor.BoxHeight
							notes[i].Width, notes[i].Height = in.tab.Width, in.tab.Height
						}
					}
					in.tab.Notes = notes
				}
			}
		}
	}

	if r.Action == "inspect" {
		if value, ok := result.(map[string]any); ok {
			value["notes"] = in.tab.Notes
		}
	}
	return result, err
}
