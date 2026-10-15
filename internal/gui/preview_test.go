package gui

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

func TestBrowserPreview(t *testing.T) {
	address := os.Getenv("FEATHER_PREVIEW_ADDR")
	if address == "" {
		t.Skip("set FEATHER_PREVIEW_ADDR for live preview")
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		t.Fatal("preview requires a loopback address")
	}
	assetPath, err := filepath.Abs("assets")
	if err != nil {
		t.Fatal(err)
	}
	if override := os.Getenv("FEATHER_PREVIEW_ASSETS"); override != "" {
		assetPath = override
	}
	workspace, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if override := os.Getenv("FEATHER_PREVIEW_WORKSPACE"); override != "" {
		workspace, err = filepath.Abs(override)
		if err != nil {
			t.Fatal(err)
		}
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	var activeMu sync.Mutex
	var active *bridge
	mux := http.NewServeMux()
	mux.HandleFunc("/wails/runtime.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		fmt.Fprint(w, previewRuntime)
	})
	mux.HandleFunc("/__input", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		message, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		activeMu.Lock()
		b := active
		activeMu.Unlock()
		if b == nil {
			http.Error(w, "preview disconnected", http.StatusServiceUnavailable)
			return
		}
		b.onMessage(nil, string(message), nil)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__log", func(w http.ResponseWriter, r *http.Request) {
		message, _ := io.ReadAll(io.LimitReader(r.Body, 8<<10))
		t.Logf("browser: %s", message)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__events", func(w http.ResponseWriter, r *http.Request) {
		cfg, warning := config.Load()
		if warning != "" {
			t.Log(warning)
		}
		notifier := core.NewNotifier()
		sessions := core.NewSessions(cfg, notifier)
		defer sessions.Shutdown()
		s := sessions.Active()
		if err := s.SetDirectory(workspace); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.Name = filepath.Base(workspace)
		s.Sidebar, s.Rail = true, true
		events := make(chan []byte, 512)
		done := make(chan struct{})
		b := &bridge{
			sessions: sessions, notifier: notifier,
			commands: make(chan func(), 4096), started: make(chan struct{}),
			pending: map[tiling.ID][]byte{}, generations: map[tiling.ID]uint64{},
			browserQueue: make(chan browserJob, 64),
			appQueue:     make(chan appJob, 64),
		}
		b.emitEvent = func(name string, value any) {
			data, err := json.Marshal(struct {
				Name string `json:"name"`
				Data any    `json:"data"`
			}{name, value})
			if err != nil {
				return
			}
			select {
			case events <- data:
			case <-done:
			}
		}
		sessions.Watch(b.onOutput, func(id tiling.ID) {
			b.outMu.Lock()
			delete(b.pending, id)
			delete(b.generations, id)
			b.outMu.Unlock()
		})
		b.seed = func() error {
			names := strings.Fields(os.Getenv("FEATHER_PREVIEW_AGENTS"))
			if len(names) == 0 {
				names = []string{"shell"}
			}
			for i, name := range names {
				axis := tiling.Horizontal
				if i == 2 {
					axis = tiling.Vertical
				}
				if _, err := s.OpenAgent(name, &axis); err != nil {
					return err
				}
			}
			return nil
		}
		activeMu.Lock()
		if active != nil {
			activeMu.Unlock()
			http.Error(w, "preview already connected", http.StatusConflict)
			return
		}
		active = b
		activeMu.Unlock()
		loopDone := make(chan struct{})
		go func() { b.loop(); close(loopDone) }()
		go b.browserLoop()
		go b.appLoop()
		defer func() {
			b.stopVoice()
			b.stopGit()
			close(done)
			activeMu.Lock()
			active = nil
			activeMu.Unlock()
			b.once.Do(func() { close(b.started) })
			select {
			case b.commands <- func() { s.Quit = true }:
			case <-loopDone:
			}
			<-loopDone
			close(b.browserQueue)
			close(b.appQueue)
		}()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		controller := http.NewResponseController(w)
		fmt.Fprint(w, ": connected\n\n")
		if err := controller.Flush(); err != nil {
			return
		}
		for {
			select {
			case data := <-events:
				controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
					return
				}
				if err := controller.Flush(); err != nil {
					return
				}
			case <-r.Context().Done():
				return
			case <-loopDone:
				return
			}
		}
	})
	mux.Handle("/", http.FileServer(http.Dir(assetPath)))
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if r.Host != address || (origin != "" && origin != "http://"+address) {
				http.Error(w, "origin rejected", http.StatusForbidden)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			mux.ServeHTTP(w, r)
		}),
	}
	defer server.Close()
	t.Logf("preview: http://%s", address)
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		t.Fatal(err)
	}
}

const previewRuntime = `
const listeners = new Map();
const terminals = new Set();
let lastState;
const BaseTerminal = window.Terminal;
window.Terminal = class extends BaseTerminal {
  constructor(options) {
    super(options);
    terminals.add(this);
    const trace = [];
    const record = kind => {
      if (!this.element) return;
      trace.push({kind, time:Math.round(performance.now()), cols:this.cols, rows:this.rows,
        base:this.buffer.active.baseY, viewport:this.buffer.active.viewportY,
        hidden:this.element.closest('.card')?.hidden});
      if (trace.length > 24) trace.shift();
      this.element.dataset.previewTrace = JSON.stringify(trace);
    };
    this.onScroll(() => record('scroll'));
    this.onRender(() => record('render'));
    this.onResize(() => record('resize'));
    this.onWriteParsed(() => record('write'));
  }
  dispose() { terminals.delete(this); super.dispose(); }
};
const stream = new EventSource('/__events');
const ready = new Promise(resolve => stream.addEventListener('open', resolve, {once:true}));
const samples = [];
let mutations = 0;
let slowFrames = 0;
const metrics = document.createElement('output');
metrics.id = 'preview-metrics';
metrics.hidden = true;
document.body.appendChild(metrics);
const pointerTrace = [];
for (const kind of ['pointerdown','pointermove','pointerup','pointercancel','gotpointercapture','lostpointercapture']) {
  document.addEventListener(kind, event => {
    const handle = document.getElementById('side-resize');
    if (!handle || (event.target !== handle && !handle.classList.contains('dragging'))) return;
    pointerTrace.push({kind, id:event.pointerId, buttons:event.buttons, x:event.clientX,
      target:event.target.id, captured:handle.hasPointerCapture(event.pointerId)});
    if (pointerTrace.length > 24) pointerTrace.shift();
    metrics.dataset.pointerTrace = JSON.stringify(pointerTrace);
  }, true);
}
new MutationObserver(records => {
  mutations += records.filter(record => record.target !== metrics && !record.attributeName?.startsWith('data-preview')).length;
}).observe(document.body, {subtree:true, attributes:true, childList:true, characterData:true});
try {
  new PerformanceObserver(list => { slowFrames += list.getEntries().length; })
    .observe({type:'longtask', buffered:true});
} catch {}
stream.onmessage = message => {
  const event = JSON.parse(message.data);
  if (event.name === 'feather:state') lastState = event.data;
  const start = performance.now();
  for (const handler of listeners.get(event.name) || []) handler({data:event.data});
  if (event.name === 'feather:state') samples.push(performance.now() - start);
};
setInterval(() => {
  for (const terminal of terminals) {
    if (!terminal.element) continue;
    const buffer = terminal.buffer.active;
    const values = {
      previewCols:terminal.cols, previewRows:terminal.rows,
      previewBase:buffer.baseY, previewViewport:buffer.viewportY,
      previewCursor:buffer.cursorY, previewLength:buffer.length,
      previewScroll:lastState?.panes?.find(pane => String(pane.id) === terminal.element.closest('.card')?.dataset.id)?.scroll ?? 'hidden'
    };
    for (const [key, value] of Object.entries(values)) {
      if (terminal.element.dataset[key] !== String(value)) terminal.element.dataset[key] = String(value);
    }
  }
  const ordered = samples.slice().sort((a,b) => a-b);
  metrics.dataset.states = String(samples.length);
  metrics.dataset.mean = String(samples.reduce((a,b) => a+b, 0) / (samples.length || 1));
  metrics.dataset.p95 = String(ordered[Math.floor(ordered.length * 0.95)] || 0);
  metrics.dataset.mutations = String(mutations);
  metrics.dataset.longTasks = String(slowFrames);
}, 1000);
export const Events = {On(name, handler) {
  if (!listeners.has(name)) listeners.set(name, []);
  listeners.get(name).push(handler);
}};
export const Window = {Minimise() {}, ToggleMaximise() {}, Close() {}};
let pending = Promise.resolve();
export const System = {invoke(message) {
  if (JSON.parse(message).t === 'quit') return;
  pending = pending.then(() => ready).then(() => fetch('/__input', {
    method:'POST', headers:{'Content-Type':'application/json'}, body:message
  })).catch(error => console.error(error));
  return pending;
}};
window.addEventListener('beforeunload', () => stream.close());
`
