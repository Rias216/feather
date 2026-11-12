package apphost

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const Guide = `# Feather native app controls

Desktop sessions:
  feather app desktop [--name NAME] [--width 1280] [--height 800]
  feather app sessions
  feather app resume SESSION_ID
  feather app rename-session SESSION_ID NAME
  feather app delete-session SESSION_ID --confirm
  feather app launch --desktop DESKTOP_ID PATH [ARGS...]
  feather app --app DESKTOP_ID windows
  feather app --app DESKTOP_ID window HWND activate|restore|minimize|maximize|snap-left|snap-right|close

desktop creates a persistent private desktop with a background and taskbar.
Launch multiple apps with --desktop ID to work together on that desktop.
Each launch still returns a separate app ID for focused controls and previews.
The desktop's snapshot includes controls from all its windows (duplicate names
require refs), and its screenshot shows the full desktop. Desktop coordinates
include title bars; app coordinates remain local to that app's client area.
Use windows for current handles/app IDs/bounds. JSON action window accepts
handle and property activate|restore|minimize|maximize|snap-left|snap-right|close, or property move with
x,y,width,height for outer desktop bounds. Never use an unobserved handle.
Apps share the desktop's dataDir, file exchange and script working directory;
their profiles and installations remain separate. Desktop sessions share the
Windows clipboard, including native apps, so Chromium renderer jobs can nest.
Closing an app leaves the desktop alive. Closing the desktop requests close on
its apps and preserves save dialogs; force-close --confirm ends the session.
Desktop files, app profiles, launches and window positions save automatically
under the user's feather/app-sessions config directory. sessionId identifies
durable storage; app IDs and HWNDs are runtime addresses. sessions lists saved
desktops; resume SESSION_ID starts new owned jobs with retained profiles/files.
Only stopped sessions can be resumed or deleted. Closing an app retains its
profile for the next matching launch; explicitly closed apps stay closed on
resume. Save document edits in the app before stopping. delete-session
requires --confirm and permanently removes saved files and profiles.
Omit --desktop to keep a
separate single-app workspace. App Lab offers both desktop and app previews;
preview selection is local and never redirects agent input.

MCP clients: run feather app mcp (stdio) with the inherited FEATHER_APP_URL and
FEATHER_APP_TOKEN. Its app tool has typed actions for list/launch,
snapshot/flow, input and close; launch/flow return controls and screenshots
return MCP images directly. Prefer this tool when
available. The owner-scoped Streamable HTTP endpoint is FEATHER_APP_URL/mcp,
with the same Bearer token. Never put tokens in prompts or committed config.

Checked flows reduce agent round trips: app --app ID flow FILE (or JSON stdin).
Use flow --text for compact action evidence and readable returned controls.
Supply an array of steps, or {"steps":[...],"query":"result text"}.
Example steps: [{"action":"fill","target":"id:101","text":"hello"},
{"action":"invoke","target":"Apply"},
{"action":"expect","target":"id:104","text":"Applied 1: hello"}]
expect polls exact text for 1500ms (timeoutMs up to 10000), without images.
Use property:"name" for a label; property:"enabled" with text:"true"/"false"
waits for button readiness before invoking, without fixed sleeps. Role-qualified targets
such as role:Text:Configure Git disambiguate identical group/text labels.
click TARGET --via input resolves live bounds and posts window input explicitly;
JSON uses via:"input". No image or remembered coordinates are needed. Native is
the default route, never silently retried through input. Verify posted actions.
An explicit type step without a target appends at focus; fill/set require targets.
Flows stop on failed checks/errors and return step results/timings. Failures add
fresh text state; successful flows skip redundant tree reads unless observe:true,
query or path is supplied.
1-32 steps, one app, no nested flows or exec. Never replay a stopped flow blindly:
completed actions are not rolled back, and failed writes may have taken effect.
Other UI activity can interleave. Window replacement stops remaining actions.
Top-level path optionally saves a screenshot; no pixels are captured by default.

Fast start: list once -> launch --overview --text PATH (ID + startup controls), or
--app ID snapshot --overview for an existing app -> one checked flow -> proof.
Add --ready TARGET before PATH to wait for a known control to be enabled before
startup discovery. readyError preserves the launched instance; do not relaunch it.
CLI list omits cached trees; list --full explicitly includes them. Successful
observe:true flows and ordinary launch discovery poll stable control state for
up to two seconds between provider reads. Stability is not task completion proof.
Isolated launches use separate Windows processes on private desktops with fresh
profiles, regular file/network permissions and a clean environment without
inherited agent credentials. Windows shares its kernel; no VM or background isolation service
is started. The app has ordinary user file access. Chromium apps share the Windows
clipboard so their renderer sandbox jobs can initialize; other apps block host
clipboard access. Launch metadata reports isolation.clipboard for the actual app.
Use import HOST [APP], files [DIR], and export APP HOST to exchange files
explicitly. Files are copied, never mounted; existing destinations are not
overwritten. Desktop sessions retain files and profiles after close/restart;
standalone apps are temporary, so export their work before closing.
app exec uses the same private desktop, profile and owned process tree.
Its working directory is private app data (PowerShell uses the App: drive).
Launch accepts --package DIR to copy additional DLLs/resources into a private writable installation;
otherwise standalone executables are staged and Windows/Program Files runtimes
use regular Windows permissions. Chromium uses a private profile;
host --user-data-dir overrides are rejected in isolated mode. Unsupported apps
fail without adopting an existing desktop process. Never kill unrelated apps.
snapshot prints compact text with actionable refs, values, patterns and bounds.
Options: --overview (navigation/buttons/inputs, including disabled controls),
--find TEXT, --interactive, --max N (up to 2000), --screenshot FILE,
--json. Search filters the bounded tree; increase --max when truncated.
Text and screenshot failures are reported independently when either succeeds.
View the saved screenshot with your image tool. Use screenshot FILE for pixels only.
Aliases: read=get, fill/set=type, invoke=click, press=key.
Use id:101 for numeric AutomationIds; bare 101 means snapshot mark 101.
CLI screenshot paths resolve in the caller's directory and return absolute paths.
Combined text/pixels share a root window but are not an atomic capture.
JSON accepts target with the same syntax as CLI targets, for example:
  {"action":"fill","app":"a1","target":"ref:WORKER:ELEMENT","text":"hello"}
PowerShell: pipe JSON to & $env:FEATHER_APP_HELPER app --app ID request
or pipe a PowerShell object through ConvertTo-Json -Depth 6 -Compress to flow.
Run directly in the current shell, without another pwsh -Command wrapper.
--app supplies the default JSON app. Batch known steps and verify the result once.

Use App Lab or feather app to launch Windows applications. Each
window has an isolated resident MTA UI Automation worker. The shipped
versioned native companion runs UIA operations without PowerShell or vision.

PowerShell: & $env:FEATHER_APP_HELPER app list
Read this guide: Get-Content -LiteralPath $env:FEATHER_APP_GUIDE
Environment variables use $env:NAME; Bash ls flags and /dev/null don't apply.
Use feather app guide for the bundled current guide after an upgrade.
If an inherited endpoint is stale, feather app connections lists saved paths
without credentials. Select the intended session explicitly with
feather app --connection FILE --app ID COMMAND. Never replay a timed-out write.

Lifecycle:
  feather app launch [--package DIR] PATH [ARGS...]
  feather app list
  feather app select ID
  feather app close [ID]
  feather app cancel-close [ID]
  feather app force-close --confirm [ID]

App Lab supports isolated launches only: every app runs on a private Windows
desktop with independent input/cursor, a fresh profile and an owning process job. Host-desktop/compatibility modes, attach, detach and native docking
are unavailable. Existing desktop apps cannot be taken over.
People can click, drag, scroll, type and paste into the selected live preview.
F6 returns keyboard focus to Feather. Fit, 1:1, zoom, Pan, quality, resolution
and expanded view are local viewer controls; preview selection never changes
the agent's target. Sessions creates, resumes, renames and stops saved desktops.
Agents operate apps and exchange files through this API.
Private desktops need no administrative setup or Windows child sessions.
Updater/splash window replacement is handled for all launched applications.
The app ID survives; old controls/refs do not.
During a windowless transition, capture can report that the app is changing
windows. Wait for the next window and inspect again before targeting controls.
wait NAME follows replacement windows. Queued agent input includes
its expected window HWND and is rejected when that window has been replaced.

Controls:
  feather app --app ID inspect [--max N]
  feather app --app ID annotate
  feather app --app ID get TARGET
  feather app --app ID click TARGET
  feather app --app ID type TARGET TEXT
  feather app --app ID focus TARGET
  feather app --app ID wait NAME [--timeout MS]
  feather app --app ID key KEY [TARGET]
  feather app --app ID scroll [up|down|left|right] [STEPS]

Targets are ref:WORKER:ELEMENT, snapshot mark, hwnd:N, id:NAME_OR_ID, or exact name/AutomationId.
Prefer ref from inspect: virtual controls often have no HWND or share one.
Inspect returns a bounded tree (300 nodes, --max up to 2000), parentRef/depth,
patterns, bounds and values, plus truncated when more controls exist. Providers
that lose controls return a partial tree with incomplete and warnings.
Duplicate names are rejected; inspect and use ref. References expire when the
provider replaces a control or its worker restarts. Re-inspect after stale refs.
Targeted type writes once and polls read-back for up to 1.5 seconds. Untargeted type/key are posted input;
read back application state to verify delivery. Unsupported patterns are errors,
not a reason to replay an action at old coordinates. Timed-out writes are never
retried automatically. Supply --app to keep actions with the intended instance.

Harness API:
  feather app request JSON
  feather app request                 # read a Request JSON object from stdin
  POST FEATHER_APP_URL/action          # same Request JSON, Bearer FEATHER_APP_TOKEN
  JSON example: {"action":"get","app":"a1","ref":"ref:WORKER:ELEMENT"}
  Native scroll: {"action":"scroll","app":"a1","ref":"ref:WORKER:ELEMENT","delta":-3}

Explicit window input / app scripting:
  feather app click X Y [--button right|middle] [--clicks N]
  feather app move X Y                  # move the virtual mouse cursor
  feather app type TEXT
  feather app exec [--shell powershell|pwsh|cmd] COMMAND
  feather app screenshot [FILE]         # JPEG preview; .png files are encoded as PNG
  feather app session-status            # check Windows child session status

Chromium browsers, known Electron apps and executables beside resources.pak
and icudtl.dat include rendering and accessibility flags for offscreen previews.
For an unrecognized Chromium app, pass --disable-backgrounding-occluded-windows
and --force-renderer-accessibility explicitly. Existing processes retain their
original launch options. Isolated Chromium always uses a private app profile.
Electron Set uses ValuePattern without necessarily focusing the input. For
subsequent keys, use key KEY INPUT_REF to focus and route to that input.

App Lab displays the live application preview and agent cursor, with direct
human input. Preview tab selection is
local and does not change the agent's active app. Pausing freezes the picture
while the agent continues working. Capture stays bounded to one in-flight frame,
backs off for unchanged pixels and pauses for hidden tabs.
Structured agent pointer requests: phase down|move|up|cancel, client x/y/button.
Structured scroll accepts wheelDelta (120 units/notch; positive up/right).
Structured resize accepts client width/height between 64 and 4096 pixels.
Session cleanup closes isolated apps. Saved desktops retain their files and
profiles; standalone app data is temporary. Explicit
close requests WM_CLOSE and keeps the app in App Lab while Save/Discard/Cancel
dialogs are open. Resolve the dialog through the app controls API. Closing
never force-kills an app after a timeout. cancel-close clears the closing notice
after cancelling inside the app. force-close requires --confirm and is available
only for processes Feather launched and owns; unsaved changes can be lost.

Native coverage depends on the app's accessibility provider. For custom canvas,
GPU-only or inaccessible controls, use the app's CLI/API/scripting interface.
A native control tree cannot invent semantics that an app does not expose.
Never print connection tokens. After Feather restarts, refresh the harness env;
connection recovery never sends a mutation to another agent's session.
`

var nextManager atomic.Int64

type instanceInternal struct {
	Instance
	saved              *sessionLease
	savedAppID         string
	cmd                *exec.Cmd
	desktop            *privateDesktop
	targetHWND         nativeHandle
	capCtx             *captureContext
	frameMu            sync.Mutex
	pointer            pointerContext
	targetMu           sync.RWMutex // protects window handoff against in-flight actions
	missingWindowSince time.Time
	launchPID          int
	beforeWindows      map[nativeHandle]bool
	retired            atomic.Bool
	// mu serializes slow, state-mutating work (inspect/click/type/exec) per
	// instance, so a hung app stalls only its own actions. Fast paths
	// (frame/key/coordinate clicks) never take it, keeping the stream alive.
	mu contextMutex
}

type owner struct {
	mu        sync.Mutex
	snapshot  atomic.Pointer[[]Instance]
	token     string
	id, label string
	instances map[string]*instanceInternal
	stopping  map[string]<-chan struct{} // saved desktops whose owned jobs are still being disposed
	order     []string
	active    string
	ctx       context.Context
	cancel    context.CancelFunc
}

type Manager struct {
	ID          string
	registryMu  sync.Mutex // serialize owner replacement/revocation and connection-file updates
	mu          sync.Mutex
	owners      map[string]*owner
	tokens      map[string]*owner
	previews    map[string]*previewTicket
	server      *http.Server
	URL         string
	GuidePath   string
	closed      bool
	parentHWND  nativeHandle
	nextInst    atomic.Int64
	nextPointer atomic.Uint64
	OnChange    func(ownerID, action string)
}

func NewManager() *Manager {
	m := &Manager{
		ID:       "app" + strconv.Itoa(int(nextManager.Add(1))),
		owners:   map[string]*owner{},
		tokens:   map[string]*owner{},
		previews: map[string]*previewTicket{},
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err == nil {
		m.URL = "http://" + ln.Addr().String()
		m.server = &http.Server{
			Handler:           http.HandlerFunc(m.serve),
			ReadHeaderTimeout: 3 * time.Second,
			ReadTimeout:       15 * time.Second,
			WriteTimeout:      125 * time.Second,
		}
		go m.server.Serve(ln)
	}
	return m
}

// The guide is consumed by child panes, which are started after the GUI is
// ready. Keep its filesystem work out of NewSession and the first window paint.
// Called with m.mu held so concurrent registrations share one guide.
func (m *Manager) ensureGuide() {
	if m.GuidePath != "" {
		return
	}
	dir, err := os.MkdirTemp("", "feather-app-guide-")
	if err != nil {
		return
	}
	path := filepath.Join(dir, "APP.md")
	if err := os.WriteFile(path, []byte(Guide), 0o600); err != nil {
		_ = os.Remove(dir)
		return
	}
	m.GuidePath = path
}

func (m *Manager) SetParentHWND(h uintptr) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.parentHWND = nativeHandle(h)
}

func (m *Manager) Register(id, label string) map[string]string {
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.revoke(id)
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)

	ctx, cancel := context.WithCancel(context.Background())
	o := &owner{
		token:     token,
		id:        id,
		label:     label,
		instances: map[string]*instanceInternal{},
		ctx:       ctx,
		cancel:    cancel,
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cancel()
		return nil
	}
	m.ensureGuide()
	guidePath := m.GuidePath
	m.owners[id] = o
	m.tokens[token] = o
	m.mu.Unlock()

	exe, _ := os.Executable()
	env := map[string]string{
		"FEATHER_APP_URL":    m.URL,
		"FEATHER_APP_TOKEN":  token,
		"FEATHER_APP_HELPER": exe,
		"FEATHER_APP_GUIDE":  guidePath,
		"PATH":               filepath.Dir(exe) + string(os.PathListSeparator) + os.Getenv("PATH"),
	}
	writeConnectionFile(m.URL+"|"+id, m.URL, token)
	return env
}

// ---------------------------------------------------------------------------
// Persisted connections
//
// A helper process (an agent harness, an editor extension) can outlive the
// feather instance that issued its credentials: feather restarts, its port and
// tokens change, and every FEATHER_APP_URL in inherited environments goes
// stale through no fault of the caller. Writing each owner's connection to a
// user-scoped file lets the user explicitly select the intended live apphost.
// An inherited connection is never replaced by another owner's credentials.
// ---------------------------------------------------------------------------

// connectionDir holds one JSON file per registered owner.
func connectionDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "feather", "app-connections")
}

// connectionFile maps an owner id to a stable filename; ids contain ':' and
// other characters that are unwelcome in paths.
func connectionFile(id string) string {
	dir := connectionDir()
	if dir == "" || id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return filepath.Join(dir, hex.EncodeToString(sum[:16])+".json")
}

func writeConnectionFile(id, url, token string) {
	path := connectionFile(id)
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	payload, err := json.Marshal(map[string]string{"url": url, "token": token})
	if err != nil {
		return
	}
	_ = os.WriteFile(path, payload, 0o600)
}

func removeConnectionFile(id string) {
	if path := connectionFile(id); path != "" {
		_ = os.Remove(path)
	}
}

// Connection is one persisted apphost endpoint a helper may recover onto.
type Connection struct {
	Path  string `json:"-"`
	URL   string `json:"url"`
	Token string `json:"token"`
}

// LoadConnections reads every persisted connection file. Files
// that do not parse are left in place: the manager removes them on revoke, so
// a stray file means the feather that wrote it may still be running.
func LoadConnections() []Connection {
	dir := connectionDir()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Connection
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var c Connection
		if json.Unmarshal(data, &c) != nil || c.URL == "" || c.Token == "" {
			continue
		}
		c.Path = path
		out = append(out, c)
	}
	return out
}

func (m *Manager) Revoke(id string) {
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.revoke(id)
}

func (m *Manager) revoke(id string) {
	removeConnectionFile(m.URL + "|" + id)
	m.mu.Lock()
	o := m.owners[id]
	if o != nil {
		delete(m.tokens, o.token)
		delete(m.owners, id)
	}
	m.mu.Unlock()
	if o == nil {
		return
	}
	o.cancel()
	o.mu.Lock()
	for _, inst := range o.instances {
		if inst.Kind == "desktop" {
			checkpointSessionLocked(o, inst)
		}
	}
	instances := make([]*instanceInternal, 0, len(o.instances))
	for _, inst := range o.instances {
		instances = append(instances, inst)
	}
	o.instances = map[string]*instanceInternal{}
	o.order = nil
	o.active = ""
	o.publishSnapshot()
	o.mu.Unlock()
	disposeInstances(instances, false)

}

func (m *Manager) Close() {
	m.registryMu.Lock()
	defer m.registryMu.Unlock()
	m.mu.Lock()
	m.closed = true
	owners := make([]*owner, 0, len(m.owners))
	for id, o := range m.owners {
		removeConnectionFile(m.URL + "|" + id)
		owners = append(owners, o)
	}
	m.owners = map[string]*owner{}
	m.tokens = map[string]*owner{}
	for _, preview := range m.previews {
		preview.cancel()
	}
	m.previews = map[string]*previewTicket{}
	if m.server != nil {
		_ = m.server.Close()
	}
	m.mu.Unlock()

	for _, o := range owners {
		o.cancel()
		o.mu.Lock()
		for _, inst := range o.instances {
			if inst.Kind == "desktop" {
				checkpointSessionLocked(o, inst)
			}
		}
		instances := make([]*instanceInternal, 0, len(o.instances))
		for _, inst := range o.instances {
			instances = append(instances, inst)
		}
		o.instances = map[string]*instanceInternal{}
		o.order = nil
		o.active = ""
		o.publishSnapshot()
		o.mu.Unlock()
		disposeInstances(instances, false)
	}
	if m.GuidePath != "" {
		_ = os.RemoveAll(filepath.Dir(m.GuidePath))
	}
}

func (m *Manager) pruneDead() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.owners {
		if !o.mu.TryLock() {
			continue
		}
		for id, done := range o.stopping {
			select {
			case <-done:
				delete(o.stopping, id)
			default:
			}
		}
		var aliveOrder []string
		var retiring []*instanceInternal
		for _, id := range o.order {
			inst := o.instances[id]
			if inst != nil && m.keepInstanceWindow(inst) {
				aliveOrder = append(aliveOrder, id)
			} else if inst != nil {
				removeSavedAppLocked(o, inst)
				o.trackSessionStop(inst)
				inst.retired.Store(true)
				retiring = append(retiring, inst)
				if inst.Kind == "desktop" {
					retiring = append(retiring, retireDesktopChildren(o, inst.ID)...)
				}
				delete(o.instances, id)
			}
		}
		for _, inst := range o.instances {
			if inst.Kind == "desktop" {
				checkpointSessionLocked(o, inst)
			}
		}
		o.order = aliveOrder
		if len(o.order) == 0 {
			o.active = ""
		} else if o.instances[o.active] == nil {
			o.active = o.order[len(o.order)-1]
		}
		o.publishSnapshot()
		o.mu.Unlock()
		if len(retiring) != 0 {
			go disposeInstances(retiring, false)
		}
	}
}

// publishSnapshot runs under the owner lock. The GUI can keep showing the last
// complete registry while launch/attach is waiting for a native window.
func (o *owner) publishSnapshot() {
	list := make([]Instance, 0, len(o.order))
	for i, id := range o.order {
		if inst := o.instances[id]; inst != nil {
			cp := inst.Instance
			if inst.Kind == "desktop" {
				for _, child := range o.instances {
					if child.DesktopID == inst.ID && child.Cursor != nil && (cp.Cursor == nil || child.Cursor.Sequence > cp.Cursor.Sequence) {
						cp.Cursor = desktopCursor(inst.HWND, child.Cursor)
					}
				}
			}
			cp.CanForceClose = inst.canForceClose()
			cp.Index, cp.Active = i+1, id == o.active
			// Control trees travel on inspect replies, not every metadata update.
			cp.Elements = nil
			list = append(list, cp)
		}
	}
	o.snapshot.Store(&list)
}

func (m *Manager) Instances() []Instance {
	m.pruneDead()
	m.mu.Lock()
	defer m.mu.Unlock()
	var list []Instance
	for _, o := range m.owners {
		if snapshot := o.snapshot.Load(); snapshot != nil {
			list = append(list, (*snapshot)...)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Owner != list[j].Owner {
			return list[i].Owner < list[j].Owner
		}
		return list[i].Index < list[j].Index
	})
	return list
}

func (m *Manager) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/preview/") {
		m.servePreview(w, r)
		return
	}
	if r.URL.Path != "/action" && r.URL.Path != "/mcp" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if r.Header.Get("Origin") != "" || "http://"+r.Host != m.URL {
		http.Error(w, "forbidden origin or host", http.StatusForbidden)
		return
	}
	auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	m.mu.Lock()
	o := m.tokens[auth]
	m.mu.Unlock()
	if o == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/mcp" {
		appMCP(func(ctx context.Context, req Request) (any, error) { return m.do(ctx, o, req) }).ServeHTTP(w, r)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		status := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		http.Error(w, err.Error(), status)
		return
	}

	var req Request
	if err := json.Unmarshal(body, &req); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Action) == "" {
		http.Error(w, "invalid request: action is required", http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), appRequestTimeout(req))
	defer cancel()
	res, err := m.do(ctx, o, req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(res)
}

// Action execution is split into three tiers so the sidebar stays
// responsive: registry mutations (launch/attach/close/select) hold the owner
// lock briefly; slow app-facing work (inspect/click/type/exec/wait) runs
// outside it, serialized only per-instance; fast paths (frame/key/coordinate
// input) never wait on either.
func (m *Manager) Do(ctx context.Context, ownerID string, req Request) (result any, err error) {
	m.mu.Lock()
	o := m.owners[ownerID]
	m.mu.Unlock()
	if o == nil {
		return nil, fmt.Errorf("unknown owner %q", ownerID)
	}
	return m.do(ctx, o, req)
}

// Retain the authenticated owner identity for the entire request, including
// nested flow/expect calls. Reusing its textual ID after revocation could route
// an in-flight old credential into a newly registered owner's apps.
func (m *Manager) do(ctx context.Context, o *owner, req Request) (result any, err error) {
	ownerID := o.id
	alias := req.Action
	req = normalizeRequest(req)
	if (alias == "fill" || alias == "set") && !hasTarget(req) {
		return nil, errors.New("fill requires a target; use type to append at focus")
	}
	if err := validateInput(req); err != nil {
		return nil, err
	}
	if req.Action == "attach" || req.Action == "detach" || req.Action == "dock" || req.Action == "sync" {
		return nil, errors.New("App Lab supports isolated apps only; desktop windows cannot be attached, detached or docked")
	}
	if req.Action == "launch" && req.Mode != "" && req.Mode != "isolated" {
		return nil, errors.New("App Lab supports isolated launches only")
	}
	if err := validateInputRoute(req); err != nil {
		return nil, err
	}
	if err := validateAppFileInput(req); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A trusted preview is pinned to one owner/root and checks its target under
	// targetMu below. Global registry/title/session sweeps belong to metadata
	// refreshes, not every captured image. A missing/replaced root closes the
	// stream; it never follows an unreviewed replacement window.
	if !req.streaming {
		m.pruneDead()
	}
	if req.AppFile != "" {
		if err := validateAppFileInput(req); err != nil {
			return nil, err
		}
		inst, _ := m.instanceFor(o, req.App)
		if inst == nil || inst.DataDir == "" {
			return nil, errors.New("no private app file location; launch the app first")
		}
		req.Text = filepath.Join(inst.DataDir, req.AppFile)
		req.AppFile = ""
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(o.ctx, cancel)
	defer stop()
	if err := o.ctx.Err(); err != nil {
		return nil, err
	}
	if req.Action != "frame" && req.Action != "screenshot" && req.Action != "list" {
		defer m.wakePreview(o, req.App)
	}
	// Keep each action on one window even if a launcher replaces its splash.
	// Registry actions manage their own lifetime and do not acquire this lock.
	switch req.Action {
	case "resize", "pointer", "stroke", "move", "click", "inspect", "annotate", "snapshot", "type", "get", "focus", "frame", "screenshot", "key", "scroll":
		if inst, id := m.instanceFor(o, req.App); inst != nil {
			req.App = id
			inst.targetMu.RLock()
			defer inst.targetMu.RUnlock()
			if req.Window != 0 && req.Window != uintptr(inst.targetHWND) {
				return nil, errors.New("app window changed; inspect the replacement before sending input")
			}
			if req.Surface != 0 && req.Surface != uintptr(activeWindow(inst.targetHWND)) && !(req.Action == "pointer" && req.Phase == "cancel") {
				return nil, errors.New("app dialog changed; wait for the current preview before sending input")
			}
		}
	}
	if !req.UserInput && (req.Action == "move" || req.Action == "click" || req.Action == "stroke" || req.Action == "pointer" && req.Phase != "cancel") {
		pointerApp, _ := m.instanceFor(o, req.App)
		var pointerSurface uintptr
		if pointerApp != nil {
			pointerSurface = uintptr(activeWindow(pointerApp.targetHWND))
		}
		defer func() {
			if err != nil || pointerApp == nil || pointerApp.retired.Load() {
				return
			}
			payload, ok := result.(map[string]any)
			if !ok {
				return
			}
			cursor, ok := payload["cursor"].([]float64)
			if !ok || len(cursor) != 2 {
				return
			}
			o.mu.Lock()
			pointerApp.Cursor = &AppPointer{X: cursor[0], Y: cursor[1], Sequence: m.nextPointer.Add(1), Action: req.Action, Surface: pointerSurface}
			o.publishSnapshot()
			o.mu.Unlock()
			if m.OnChange != nil {
				m.OnChange(ownerID, "pointer")
			}
		}()
	}
	if req.Action == "move" {
		inst, _ := m.instanceFor(o, req.App)
		if inst == nil {
			return nil, fmt.Errorf("no active app instance")
		}
		if inst.retired.Load() {
			return nil, errors.New("app instance is closed")
		}
		return map[string]any{"movedTo": []float64{req.X, req.Y}, "cursor": []float64{req.X, req.Y}}, sendWindowMouseMove(inst.targetHWND, req.X, req.Y)
	}
	if req.Action == "pointer" {
		inst, _ := m.instanceFor(o, req.App)
		if inst == nil || inst.retired.Load() {
			return nil, errors.New("app instance is closed")
		}
		return map[string]any{"phase": req.Phase, "cursor": []float64{req.X, req.Y}}, inst.pointer.send(inst.targetHWND, req)
	}
	if req.Action == "stroke" {
		inst, _ := m.instanceFor(o, req.App)
		if inst == nil || inst.retired.Load() {
			return nil, errors.New("app instance is closed")
		}
		if err := validateStroke(req); err != nil {
			return nil, err
		}
		last := req.Points[len(req.Points)-1]
		delivery := "processed"
		if req.Stamp {
			delivery = "brush-stamps"
		}
		return map[string]any{"points": len(req.Points), "cursor": last, "delivery": delivery}, inst.pointer.stroke(ctx, inst.targetHWND, req)
	}
	if req.Action == "resize" {
		inst, _ := m.instanceFor(o, req.App)
		if inst == nil || inst.retired.Load() {
			return nil, errors.New("app instance is closed")
		}
		if inst.Kind == "desktop" && (req.Width < 640 || req.Height < 480) {
			return nil, errors.New("desktop dimensions must be at least 640 by 480")
		}
		if inst.Docked {
			return nil, errors.New("undock the app before fitting its preview")
		}
		inst.pointer.cancel()
		if err := resizeWindowClient(inst.targetHWND, req.Width, req.Height); err != nil {
			return nil, err
		}
		width, height := windowClientSize(inst.targetHWND)
		var fitErr error
		if inst.Kind == "desktop" {
			fitErr = constrainDesktopWindows(inst.desktop, width, height)
		}
		o.mu.Lock()
		inst.Width, inst.Height = width, height
		o.publishSnapshot()
		o.mu.Unlock()
		if m.OnChange != nil {
			m.OnChange(ownerID, "resize")
		}
		return map[string]any{"resized": true, "width": width, "height": height}, fitErr
	}
	if req.Action == "click" && (req.Coordinates || req.X != 0 || req.Y != 0) && !hasTarget(req) {
		inst, _ := m.instanceFor(o, req.App)
		if inst == nil {
			return nil, fmt.Errorf("no active app instance")
		}
		if inst.retired.Load() {
			return nil, errors.New("app instance is closed")
		}
		return map[string]any{"clickedAt": []float64{req.X, req.Y}, "cursor": []float64{req.X, req.Y}}, sendWindowMouse(inst.targetHWND, req.X, req.Y, req.Button, req.Clicks)
	}
	switch req.Action {
	case "sessions", "resume", "rename-session", "delete-session":
		return m.doSavedSession(ctx, o, req)
	case "flow":
		return m.doFlow(ctx, o, req)
	case "import", "export", "files":
		return m.doFiles(ctx, o, req)
	case "expect":
		return m.expectValue(ctx, o, req)
	case "snapshot":
		return m.doSnapshot(ctx, o, req)
	case "session-status":
		return GetChildSessionStatus(), nil
	case "session-enable":
		return nil, errors.New("App Lab private desktops need no child-session setup; machine-wide provisioning is unavailable through an app connection")
	case "desktop", "list", "select", "launch", "close", "cancel-close", "force-close", "unannotate":
		return m.doRegistry(ctx, o, ownerID, req)
	case "windows", "window", "desktop-theme":
		return m.doDesktopWindow(o, req)
	case "diagnostics", "inspect", "annotate", "click", "type", "get", "wait", "exec", "focus":
		if req.Action == "wait" {
			return m.waitForControl(ctx, o, req)
		}
		return m.doScoped(ctx, o, req)
	case "frame", "screenshot":
		return m.doFrame(o, req)
	case "key", "scroll":
		if hasTarget(req) {
			return m.doScoped(ctx, o, req)
		}
		return m.doInput(ctx, o, req)
	}
	return nil, fmt.Errorf("unknown action %q", req.Action)
}

// instanceFor returns the target instance without holding any lock.
func (m *Manager) instanceFor(o *owner, id string) (*instanceInternal, string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if id == "" {
		id = o.active
	}
	return o.instances[id], id
}

// doRegistry serializes owner-registry mutations. Launch may wait for a native
// window; Instances serves the last published snapshot during that wait.
func (m *Manager) doRegistry(ctx context.Context, o *owner, ownerID string, req Request) (any, error) {
	if req.Action == "launch" || req.Action == "desktop" {
		return m.launch(ctx, o, ownerID, req)
	}
	var retiring []*instanceInternal
	o.mu.Lock()
	changed := ""
	defer func() {
		o.publishSnapshot()
		o.mu.Unlock()
		disposeInstances(retiring, true)
		if changed != "" && m.OnChange != nil {
			m.OnChange(ownerID, changed)
		}
	}()

	activeID := req.App
	if activeID == "" {
		activeID = o.active
	}

	switch req.Action {
	case "list":
		list := make([]Instance, 0, len(o.order))
		for i, id := range o.order {
			if in := o.instances[id]; in != nil {
				cp := in.Instance
				cp.CanForceClose = in.canForceClose()
				cp.Index = i + 1
				cp.Active = id == o.active
				list = append(list, cp)
			}
		}
		return list, nil

	case "select":
		if o.instances[req.App] == nil {
			return nil, fmt.Errorf("app %q not found", req.App)
		}
		o.active = req.App
		return map[string]any{"active": req.App}, nil

	case "unannotate":
		if inst := o.instances[activeID]; inst != nil {
			inst.Marks = 0
		}
		return map[string]any{"marks": 0}, nil

	case "close":
		inst := o.instances[activeID]
		if inst == nil {
			changed = "close"
			return map[string]any{"closed": activeID, "active": o.active}, nil
		}
		if req.Window != 0 && req.Window != uintptr(inst.targetHWND) {
			return nil, errors.New("app window changed; inspect before closing")
		}
		// Post once and retain all ownership, capture and UIA resources. An app
		// may display a save dialog for arbitrarily long, or cancel closing.
		if !inst.Closing {
			if inst.Kind == "desktop" {
				checkpointSessionLocked(o, inst)
			}
			inst.Closing = true
			inst.pointer.cancel()
			inst.targetMu.RLock()
			if isWindowAlive(inst.targetHWND, inst.PID) {
				postWindowClose(inst.targetHWND)
			}
			inst.targetMu.RUnlock()
		}
		changed = "closing"
		return map[string]any{"closing": activeID, "active": o.active}, nil
	case "cancel-close":
		inst := o.instances[activeID]
		if inst == nil {
			return nil, fmt.Errorf("app %q not found", activeID)
		}
		if req.Window != 0 && req.Window != uintptr(inst.targetHWND) {
			return nil, errors.New("app window changed; inspect before cancelling close")
		}
		inst.Closing = false
		if inst.Kind == "desktop" {
			desktopCancelClose(inst.HWND)
		}
		changed = "close-cancelled"
		return map[string]any{"closing": false, "active": o.active}, nil
	case "force-close":
		inst := o.instances[activeID]
		if req.Action == "force-close" {
			if !req.Confirm {
				return nil, errors.New("confirmation required: force close can discard unsaved changes")
			}
			if inst != nil && !inst.canForceClose() {
				return nil, errors.New("force close is only available for app processes Feather launched and owns; close or detach this window instead")
			}
		}
		if inst != nil {
			if inst.Kind == "desktop" {
				checkpointSessionLocked(o, inst)
				o.trackSessionStop(inst)
			} else {
				removeSavedAppLocked(o, inst)
			}
			inst.retired.Store(true)
			retiring = append(retiring, inst)
			if inst.Kind == "desktop" {
				retiring = append(retiring, retireDesktopChildren(o, inst.ID)...)
			}
			delete(o.instances, activeID)
		}
		var newOrder []string
		for _, id := range o.order {
			if id != activeID && o.instances[id] != nil {
				newOrder = append(newOrder, id)
			}
		}
		o.order = newOrder
		if o.instances[o.active] == nil {
			if len(o.order) > 0 {
				o.active = o.order[len(o.order)-1]
			} else {
				o.active = ""
			}
		}
		changed = "close"
		return map[string]any{"closed": activeID, "active": o.active}, nil

	}
	return nil, fmt.Errorf("unknown registry action %q", req.Action)
}

// doFrame streams window frames. It runs outside both locks except for a
// short window while the GDI capture itself happens, so an idle or hung app
// cannot stall input or other instances. Each caller supplies its own revision.
var errFrameBusy = errors.New("app frame capture is already in progress")

func (m *Manager) doFrame(o *owner, req Request) (any, error) {
	inst, activeID := m.instanceFor(o, req.App)
	if inst == nil {
		return nil, fmt.Errorf("no active app instance")
	}

	if req.Action == "frame" {
		if !inst.frameMu.TryLock() {
			return nil, errFrameBusy
		}
	} else {
		inst.frameMu.Lock()
	}
	defer inst.frameMu.Unlock()
	if inst.retired.Load() {
		return nil, errors.New("app instance is closed")
	}
	if inst.targetHWND != 0 && !isWindowAlive(inst.targetHWND, inst.PID) {
		if inst.desktop != nil || inst.cmd != nil {
			return nil, fmt.Errorf("app is changing windows; inspect or capture again when its next window appears")
		}
		// The window is gone: reap the instance so the tab closes cleanly.
		o.mu.Lock()
		go disposeInstance(inst, false)
		delete(o.instances, activeID)
		var newOrder []string
		for _, id := range o.order {
			if id != activeID && o.instances[id] != nil {
				newOrder = append(newOrder, id)
			}
		}
		o.order = newOrder
		if len(o.order) > 0 {
			o.active = o.order[len(o.order)-1]
		} else {
			o.active = ""
		}
		o.publishSnapshot()
		o.mu.Unlock()
		return map[string]any{"closed": activeID, "active": o.active}, nil
	}
	if inst.targetHWND == 0 {
		return nil, fmt.Errorf("app window not found")
	}

	quality := req.Quality
	if quality <= 0 {
		quality = 60
	}
	maxWidth := req.MaxWidth
	if req.Action == "screenshot" && quality == 60 {
		quality = 90
	}

	if inst.capCtx == nil {
		inst.capCtx = newCaptureContext()
	}
	revision := req.Revision
	if req.Action == "screenshot" || req.Landmarks {
		revision = ""
	}
	window := uintptr(activeWindow(inst.targetHWND))
	registerWorkerDesktop(window, inst.desktop)
	frame, err := inst.capCtx.captureFrameStreaming(window, quality, maxWidth, revision, req.Action == "frame" && req.Patches, req.streaming)
	if err != nil {
		return nil, err
	}
	copyFrame := *frame
	frame = &copyFrame
	frame.Surface = window
	frame.Cursor = nil
	frame.Regions = nil
	if req.Landmarks {
		frame.Regions, err = frameRegions(frame)
		if err != nil {
			return nil, err
		}
	}

	o.mu.Lock()
	if inst.Cursor != nil && inst.Cursor.Surface == window {
		cursor := *inst.Cursor
		frame.Cursor = &cursor
	}
	if inst.Kind == "desktop" {
		for _, child := range o.instances {
			if child.DesktopID == inst.ID && child.Cursor != nil && (frame.Cursor == nil || child.Cursor.Sequence > frame.Cursor.Sequence) {
				frame.Cursor = desktopCursor(window, child.Cursor)
			}
		}
	}
	// A capture can finish after a concurrent resize. Its pixels describe the
	// previous size (or a modal surface), so they cannot update root geometry.
	width, height := windowClientSize(inst.targetHWND)
	if width > 0 && height > 0 && (inst.Width != width || inst.Height != height) {
		inst.Width, inst.Height = width, height
		o.publishSnapshot()
	}
	o.mu.Unlock()
	if req.Action == "screenshot" && req.Path != "" {
		data := frame.Data
		if idx := strings.Index(data, ","); idx >= 0 {
			data = data[idx+1:]
		}
		raw, derr := base64.StdEncoding.DecodeString(data)
		if derr != nil {
			return nil, derr
		}
		if strings.EqualFold(filepath.Ext(req.Path), ".png") {
			img, _, err := image.Decode(bytes.NewReader(raw))
			if err != nil {
				return nil, err
			}
			var encoded bytes.Buffer
			if err := png.Encode(&encoded, img); err != nil {
				return nil, err
			}
			raw = encoded.Bytes()
		}
		if err := os.MkdirAll(filepath.Dir(req.Path), 0o700); err != nil {
			return nil, fmt.Errorf("create screenshot directory: %w", err)
		}
		if werr := os.WriteFile(req.Path, raw, 0o644); werr != nil {
			return nil, werr
		}
		return map[string]any{"saved": req.Path, "width": frame.Width, "height": frame.Height}, nil
	}

	return frame, nil
}

// doInput is the lock-free fast path for keyboard and scroll input. It keeps
// the agent-to-app loop feeling native even while a slow action runs.
func (m *Manager) doInput(ctx context.Context, o *owner, req Request) (any, error) {
	inst, _ := m.instanceFor(o, req.App)
	if inst == nil {
		return nil, fmt.Errorf("no active app instance")
	}
	if inst.retired.Load() {
		return nil, errors.New("app instance is closed")
	}
	switch req.Action {
	case "key":
		if hasTarget(req) {
			return nil, fmt.Errorf("targeted key must use the scoped input path")
		}
		if handled, err := desktopShortcut(uintptr(inst.targetHWND), req.Key); handled {
			return map[string]any{"key": req.Key, "delivery": "private-desktop"}, err
		}
		if modifiers, key := parseKeyCombo(req.Key); inst.desktop != nil && len(modifiers) > 0 {
			window := uintptr(activeWindow(nativeHandle(desktopKeyboardWindow(uintptr(inst.targetHWND)))))
			registerWorkerDesktop(window, inst.desktop)
			return uiaCall(ctx, "key", map[string]any{"hwnd": window, "vk": key, "modifiers": modifiers})
		}
		return map[string]any{"key": req.Key}, sendWindowKey(inst.targetHWND, req.Key)
	case "scroll":
		horizontal := strings.EqualFold(req.Key, "horizontal") || strings.EqualFold(req.Key, "h")
		if req.WheelDelta != 0 {
			return map[string]any{"wheelDelta": req.WheelDelta}, sendWindowWheel(inst.targetHWND, req.X, req.Y, req.WheelDelta, horizontal)
		}
		delta := req.Delta
		if delta == 0 {
			delta = -3 // default: a few notches down
		}
		if err := sendWindowScroll(inst.targetHWND, req.X, req.Y, delta, horizontal); err != nil {
			return nil, err
		}
		return map[string]any{"scrolled": delta, "x": req.X, "y": req.Y}, nil
	}
	return nil, fmt.Errorf("unknown input action %q", req.Action)
}

// doScoped runs the slow, app-facing actions outside the owner lock but
// under the instance lock, so a hung app only stalls its own queue.
func (m *Manager) doScoped(ctx context.Context, o *owner, req Request) (any, error) {
	inst, _ := m.instanceFor(o, req.App)
	if inst == nil {
		return nil, fmt.Errorf("no active app instance")
	}
	if inst.retired.Load() {
		return nil, errors.New("app instance is closed")
	}

	// exec does not need the instance lock: it is a standalone shell command.
	if req.Action == "exec" {
		return m.doExec(ctx, o, req)
	}
	if req.Action == "diagnostics" {
		return inst.desktop.startupSnapshot(), nil
	}

	if req.Action == "type" && !hasTarget(req) {
		return m.scopedType(ctx, inst, req)
	}
	if err := inst.mu.LockContext(ctx); err != nil {
		return nil, err
	}
	defer inst.mu.Unlock()
	if inst.retired.Load() {
		return nil, errors.New("app instance is closed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Handle != 0 {
		if err := validateControlHandle(inst.targetHWND, req.Handle); err != nil {
			return nil, err
		}
	}

	switch req.Action {
	case "inspect", "annotate":
		elements, truncated, warnings, err := uiaInspectDetailed(ctx, uintptr(inst.targetHWND), inst.PID, req.MaxElements)
		if err != nil {
			return nil, err
		}
		o.mu.Lock()
		inst.Elements = elements
		inst.Marks = len(elements)
		o.mu.Unlock()
		return map[string]any{"marks": len(elements), "elements": elements, "truncated": truncated, "incomplete": len(warnings) > 0, "warnings": warnings}, nil

	case "click":
		return m.scopedClick(ctx, inst, req)

	case "type":
		return m.scopedType(ctx, inst, req)

	case "focus":
		elem, err := resolveElement(inst, req, true)
		if err != nil {
			return nil, err
		}
		return map[string]any{"focused": true}, uiaFocus(ctx, uintptr(inst.targetHWND), elem)
	case "key":
		elem, err := resolveElement(inst, req, true)
		if err != nil {
			return nil, err
		}
		if err := uiaFocus(ctx, uintptr(inst.targetHWND), elem); err != nil {
			return nil, err
		}
		return m.doInput(ctx, o, Request{Action: "key", App: inst.ID, Key: req.Key, UserInput: req.UserInput})
	case "scroll":
		elem, err := resolveElement(inst, req, false)
		if err != nil {
			return nil, err
		}
		return uiaCall(ctx, "scroll", elementPayload(inst, elem, map[string]any{"delta": req.Delta, "key": req.Key}))
	case "get":
		return m.scopedGet(ctx, inst, req)

	}
	return nil, fmt.Errorf("unknown scoped action %q", req.Action)
}

func hasTarget(req Request) bool {
	return req.Ref != "" || req.Handle != 0 || req.Mark > 0 || req.ElementID != ""
}

// Never guess the first of duplicate names or HWNDs shared by virtual controls.
func findElement(inst *instanceInternal, req Request) (UIElement, bool) {
	var found UIElement
	count := 0
	for _, e := range inst.Elements {
		match := false
		switch {
		case req.Ref != "":
			match = e.Ref == req.Ref
		case req.Handle != 0:
			match = e.Handle == req.Handle
		case req.Mark > 0:
			match = e.Mark == req.Mark
		case req.ElementID != "":
			match = strings.EqualFold(e.ID, req.ElementID) || strings.EqualFold(e.Name, req.ElementID)
		}
		if match {
			found = e
			count++
		}
	}
	return found, count == 1
}
func resolveElement(inst *instanceInternal, req Request, allowRoot bool) (UIElement, error) {
	if req.Ref != "" {
		return UIElement{Ref: req.Ref}, nil
	}
	if req.Handle != 0 {
		return UIElement{Handle: req.Handle}, nil
	}
	if req.Mark > 0 {
		if e, ok := findElement(inst, req); ok {
			return e, nil
		}
		return UIElement{}, fmt.Errorf("mark %d unavailable; inspect again", req.Mark)
	}
	// Resolve live by exact name/id, even if a previous snapshot had a match.
	if req.ElementID != "" {
		return UIElement{ID: req.ElementID, Type: req.Role}, nil
	}
	if allowRoot {
		return UIElement{}, nil
	}
	return UIElement{}, fmt.Errorf("action requires ref, mark, hwnd, or exact name/id")
}
func elementPayload(inst *instanceInternal, e UIElement, extra map[string]any) map[string]any {
	if extra == nil {
		extra = map[string]any{}
	}
	extra["hwnd"] = uintptr(inst.targetHWND)
	extra["ref"] = e.Ref
	extra["handle"] = e.Handle
	extra["elementId"] = e.ID
	extra["role"] = e.Type
	return extra
}
func (m *Manager) scopedClick(ctx context.Context, inst *instanceInternal, req Request) (any, error) {
	if !hasTarget(req) && (req.Coordinates || req.X != 0 || req.Y != 0) {
		return map[string]any{"clickedAt": []float64{req.X, req.Y}, "cursor": []float64{req.X, req.Y}}, sendWindowMouse(inst.targetHWND, req.X, req.Y, req.Button, req.Clicks)
	}
	e, err := resolveElement(inst, req, false)
	if err != nil {
		return nil, err
	}
	if req.Via == "input" {
		bounds, err := uiaCall(ctx, "bounds", elementPayload(inst, e, nil))
		if err != nil {
			return nil, err
		}
		x, y := num(bounds["x"])+num(bounds["width"])/2, num(bounds["y"])+num(bounds["height"])/2
		if err := sendWindowMouse(inst.targetHWND, x, y, req.Button, req.Clicks); err != nil {
			return nil, err
		}
		return map[string]any{"delivery": "posted", "via": "input", "clickedAt": []float64{x, y}, "cursor": []float64{x, y}}, nil
	}
	if req.Button != "" && req.Button != "left" || req.Clicks > 1 {
		return nil, fmt.Errorf("native invoke supports one left click; use explicit coordinates for other mouse input")
	}
	res, err := invokeElement(ctx, inst.targetHWND, inst.PID, e)
	if res != nil {
		if cursor, ok := res["cursor"].([]any); ok && len(cursor) == 2 {
			res["cursor"] = []float64{num(cursor[0]), num(cursor[1])}
		}
	}
	return res, err
}
func (m *Manager) scopedType(ctx context.Context, inst *instanceInternal, req Request) (any, error) {
	if !hasTarget(req) {
		return map[string]any{"text": req.Text, "delivery": "posted"}, typeDirect(inst.targetHWND, req.Text)
	}
	e, err := resolveElement(inst, req, false)
	if err != nil {
		return nil, err
	}
	if err = typeElement(ctx, inst.targetHWND, inst.PID, e, req.Text); err != nil {
		return nil, err
	}
	result := map[string]any{"typed": req.Text, "verified": true}
	if req.Commit != "" {
		if err = uiaFocus(ctx, uintptr(inst.targetHWND), e); err != nil {
			return result, fmt.Errorf("text written; commit focus failed: %w", err)
		}
		if err = sendWindowKey(inst.targetHWND, req.Commit); err != nil {
			return result, fmt.Errorf("text written; commit key failed: %w", err)
		}
		result["commit"], result["commitDelivery"] = req.Commit, "posted to field"
	}
	return result, nil
}
func (m *Manager) scopedGet(ctx context.Context, inst *instanceInternal, req Request) (any, error) {
	e, err := resolveElement(inst, req, false)
	if err != nil {
		return nil, err
	}
	return uiaCall(ctx, "getvalue", elementPayload(inst, e, nil))
}

// Release window/provider locks between read-only probes so an updater can
// hand off while a caller waits for controls in the replacement window.
func (m *Manager) waitForControl(ctx context.Context, o *owner, req Request) (any, error) {
	if req.TimeoutMs < 0 || req.TimeoutMs > 120000 {
		return nil, errors.New("wait timeoutMs must be between 0 and 120000")
	}
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if !hasTarget(req) && req.Text != "" {
		parseTarget(&req, req.Text)
		if err := validateInput(req); err != nil {
			return nil, err
		}
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	_, req.App = m.instanceFor(o, req.App)
	for {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("wait: %w", err)
		}
		m.pruneDead()
		inst, _ := m.instanceFor(o, req.App)
		if inst == nil || inst.retired.Load() {
			return nil, errors.New("app instance is closed")
		}
		res, err := func() (map[string]any, error) {
			inst.targetMu.RLock()
			defer inst.targetMu.RUnlock()
			if inst.retired.Load() {
				return nil, errors.New("app instance is closed")
			}
			if !isWindowAlive(inst.targetHWND, inst.PID) {
				return nil, nil
			}
			if !hasTarget(req) {
				return map[string]any{"found": true, "hwnd": uintptr(inst.targetHWND)}, nil
			}
			if err := inst.mu.LockContext(ctx); err != nil {
				return nil, err
			}
			defer inst.mu.Unlock()
			element, err := resolveElement(inst, req, false)
			if err != nil {
				return nil, err
			}
			value, err := uiaCall(ctx, "find", elementPayload(inst, element, nil))
			if err != nil && !isWindowAlive(inst.targetHWND, inst.PID) {
				return nil, nil
			}
			return value, err
		}()
		if res != nil && err == nil {
			res["found"] = true
			return res, nil
		}
		if err != nil {
			var native *nativeError
			if !errors.As(err, &native) || (native.Code != "stale_reference" && !strings.HasPrefix(native.Message, "control not found:")) {
				return nil, err
			}
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

// doExec runs a script in a subshell. Unlike the scoped actions it never
// touches an instance lock, so a long-running script never freezes the app.
func (m *Manager) doExec(ctx context.Context, o *owner, req Request) (any, error) {
	if req.Text == "" {
		return nil, fmt.Errorf("exec requires command or script text")
	}
	inst, _ := m.instanceFor(o, req.App)
	if inst == nil || inst.retired.Load() {
		return nil, errors.New("no active app instance")
	}
	if value, handled, err := isolatedExec(ctx, inst.desktop, req); handled {
		return value, err
	}
	shell := strings.ToLower(req.Shell)
	var cmd *exec.Cmd
	switch shell {
	case "cmd":
		cmd = exec.CommandContext(ctx, "cmd.exe", "/c", req.Text)
	case "pwsh", "pwsh.exe":
		cmd = exec.CommandContext(ctx, "pwsh.exe", "-NoProfile", "-NonInteractive", "-Command", req.Text)
	default:
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", req.Text)
	}
	cmd.SysProcAttr = execHideWindow()
	out, err := cmd.CombinedOutput()
	result := map[string]any{"output": string(out)}
	if err != nil {
		result["error"] = err.Error()
		if exitErr, ok := err.(*exec.ExitError); ok {
			result["exitCode"] = exitErr.ExitCode()
		}
	}
	return result, nil
}
