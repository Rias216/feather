// Package gui runs a session in a window of its own.
//
// The split of work: Go owns everything — the layout tree, the keymap, the
// panes — exactly as it does in the terminal. The webview owns only drawing.
// Workspace commands use the same session code as the terminal frontend. The
// page handles local editing, selection and search, and sends intent to Go;
// process input and changes to the workspace always go through the bridge.
package gui

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/color"
	"log"
	"math"
	"strings"
	"sync"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Rias216/feather/internal/apphost"
	"github.com/Rias216/feather/internal/browse"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

//go:embed assets
var assets embed.FS

//go:embed assets/icon.png
var windowIcon []byte

// frame is the shortest gap between pushes to the page, matching the terminal
// frontend. Coalescing output is what keeps a chatty pane cheap.
const frame = 8 * time.Millisecond

const metadataFrame = 100 * time.Millisecond

// Run opens the window and drives the session in it until it quits.
func Run(sessions *core.Sessions, notifier *core.Notifier, seed func() error) error {
	windowsOptions, err := desktopOptions()
	if err != nil {
		return err
	}
	session := sessions.Active()
	b := &bridge{
		sessions:            sessions,
		notifier:            notifier,
		seed:                seed,
		commands:            make(chan func(), 4096),
		pending:             map[tiling.ID][]byte{},
		generations:         map[tiling.ID]uint64{},
		browserQueue:        make(chan browserJob, 64),
		appQueue:            make(chan appJob, 64),
		started:             make(chan struct{}),
		defaultSidebarWidth: session.Cfg.Sidebar.Width,
	}
	// The sidebar and the session rail are window-mode defaults. A terminal is
	// usually too narrow to give up forty columns of panel, and the session
	// refuses to anyway.
	session.Sidebar = session.Cfg.Sidebar.Open
	session.Rail = true
	// Selecting and copying are left to the terminal widget in the page, which
	// already does word and line selection properly. Every session gets both
	// callbacks, including the ones opened later.
	sessions.Watch(b.onPaneOutput, b.closeOutput)

	theme := session.Cfg.Theme
	app := application.New(application.Options{
		Name:        "feather",
		Description: "A tiling harness for coding agents",
		// Window icon for the taskbar, title bar and Alt+Tab. Wails prefers
		// the icon resource in the exe and falls back to these bytes.
		Icon:    windowIcon,
		Windows: windowsOptions,
		Assets: application.AssetOptions{
			Handler: assetHandler(assets),
		},
		RawMessageHandler: b.onMessage,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	b.app = app

	gui := session.Cfg.GUI
	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                       "feather",
		Title:                      "feather",
		Width:                      gui.Cols*8 + gui.Padding*2,
		Height:                     gui.Rows*17 + gui.Padding*2 + 98,
		MinWidth:                   900,
		MinHeight:                  580,
		Frameless:                  true,
		DefaultContextMenuDisabled: true,
		// Painted before the page loads, so starting up does not flash white.
		BackgroundColour: rgba(shade(theme.Surface, 0.82)),
		URL:              "/",
		Windows: application.WindowsWindow{
			// feather's palette is dark whatever the system is set to, and a
			// light title bar above it looks like a mistake.
			Theme: application.Dark,
		},
	})

	b.window = win

	go b.browserLoop()
	go b.appLoop()
	go b.loop()
	defer b.stopGit()
	defer b.stopVoice()
	defer b.stopOutput()
	return app.Run()
}

// ---------------------------------------------------------------------------
// Bridge
// ---------------------------------------------------------------------------

type bridge struct {
	voice      voiceBridge
	sessions   *core.Sessions
	notifier   *core.Notifier
	app        *application.App
	window     *application.WebviewWindow
	seed       func() error
	emitEvent  func(string, any)
	lastState  time.Time
	parentHWND uintptr

	defaultSidebarWidth int

	// commands funnels work from the webview's threads onto the one goroutine
	// allowed to touch the session.
	commands chan func()
	started  chan struct{}
	once     sync.Once

	// pending buffers pane output between frames, so a build log arrives as one
	// message rather than thousands.
	outMu         sync.Mutex
	pending       map[tiling.ID][]byte
	generations   map[tiling.ID]uint64
	output        *outputFlow
	browserQueue  chan browserJob
	browserMu     sync.Mutex
	browserFrames map[string]*browserFrameRequest
	appQueue      chan appJob
	gitQueue      chan gitJob
	avatarQueue   chan gitJob
	gitContext    context.Context
	gitCancel     context.CancelFunc
	gitDone       chan struct{}
	gitSessions   map[*core.Session]gitIdentity
	gitNext       uint64
	gitExecute    gitExecutor

	metricsMu        sync.Mutex
	cellW            float64
	cellH            float64
	pixelW           int
	pixelH           int
	topInset         int
	bottomInset      int
	titleHeight      int
	contentPadding   int
	railCols         int
	workspacePadding *int
}

// session is whichever session is on screen. It is read afresh everywhere
// rather than held, because switching sessions changes it under the caller.
func (b *bridge) session() *core.Session { return b.sessions.Active() }

// onMessage is the only way the page can reach Go. It parses and queues; the
// work happens on the session goroutine.
func (b *bridge) onMessage(_ application.Window, message string, _ *application.OriginInfo) {
	var msg inbound
	if err := json.Unmarshal([]byte(message), &msg); err != nil {
		return
	}
	if msg.T == "outputAck" || msg.T == "outputError" {
		b.acknowledgeOutput(msg.Viewer, tiling.ID(msg.ID), msg.Generation, msg.End, msg.T == "outputError")
		return
	}
	if msg.T == "hello" && msg.Viewer != "" && !b.beginOutput(msg.Viewer) {
		b.emit("feather:fatal", "This terminal view was replaced. Close Feather and open it again to restore a consistent terminal session.")
		return
	}

	// Metrics are recorded here rather than on the session goroutine, because
	// that goroutine is waiting for the first of them before it starts. Closing
	// started is what releases it, and it cannot be the one to do that.
	if msg.T == "hello" || msg.T == "metrics" {
		b.metricsMu.Lock()
		b.cellW, b.cellH = msg.CellW, msg.CellH
		b.pixelW, b.pixelH = msg.PixelW, msg.PixelH
		b.topInset, b.bottomInset = max(msg.TopInset, 0), max(msg.BottomInset, 0)
		b.titleHeight, b.contentPadding = max(msg.TitleHeight, 0), max(msg.ContentPadding, 0)
		b.railCols = msg.RailCols
		b.workspacePadding = msg.WorkspacePadding
		b.metricsMu.Unlock()
		if msg.T == "hello" {
			b.once.Do(func() { close(b.started) })
			return
		}
	}

	select {
	case b.commands <- func() { b.apply(msg) }:
	default:
		if msg.T == "git" {
			b.emit("feather:git", gitReply(msg, "application queue is full"))
		}
		if msg.T == "voice" {
			b.emit("feather:voice", map[string]any{"requestId": msg.RequestID, "type": "result", "error": "application queue is full"})
		}
		if msg.T == "browserAction" {
			b.emit("feather:browser", browserReply(msg, nil, "application queue is full"))
		}
		if msg.T == "appAction" {
			b.emit("feather:app", appReply(msg, nil, "application queue is full"))
		}
		// The queue is thousands deep; if it is full the session goroutine is
		// wedged and dropping one more event changes nothing.
	}
}

type inbound struct {
	T                string          `json:"t"`
	Viewer           string          `json:"viewer"`
	Generation       uint64          `json:"generation"`
	End              uint64          `json:"end"`
	Owner            string          `json:"owner"`
	App              string          `json:"app"`
	Request          browse.Request  `json:"request"`
	AppRequest       apphost.Request `json:"appRequest"`
	Confirm          bool            `json:"confirm"`
	ConfirmationID   string          `json:"confirmationId"`
	RequestID        string          `json:"requestId"`
	VoiceSettings    *config.Voice   `json:"voiceSettings"`
	Harness          string          `json:"harness"`
	Action           string          `json:"action"`
	Root             string          `json:"root"`
	Session          string          `json:"session"`
	SessionID        string          `json:"sessionId"`
	Path             string          `json:"path"`
	Staged           bool            `json:"staged"`
	Combined         bool            `json:"combined"`
	Remote           string          `json:"remote"`
	Create           bool            `json:"create"`
	ExpectedBranch   string          `json:"expectedBranch"`
	ExpectedUpstream string          `json:"expectedUpstream"`
	ExpectedHead     string          `json:"expectedHead"`
	Query            string          `json:"query"`
	State            string          `json:"state"`
	Page             int             `json:"page"`
	Number           int             `json:"number"`
	// Metrics, sent on startup and on every window resize.
	CellW            float64 `json:"cellW"`
	CellH            float64 `json:"cellH"`
	PixelW           int     `json:"pixelW"`
	PixelH           int     `json:"pixelH"`
	TopInset         int     `json:"topInset"`
	BottomInset      int     `json:"bottomInset"`
	TitleHeight      int     `json:"titleHeight"`
	ContentPadding   int     `json:"contentPadding"`
	RailCols         int     `json:"railCols"`
	WorkspacePadding *int    `json:"workspacePadding"`
	// Keys.
	Key   string `json:"key"`
	Ctrl  bool   `json:"ctrl"`
	Alt   bool   `json:"alt"`
	Shift bool   `json:"shift"`
	Meta  bool   `json:"meta"`
	// Paste.
	Text string `json:"text"`
	// Direct commands from clickable chrome.
	ID    int `json:"id"`
	Index int `json:"index"`
	// Tiles being rearranged, opened and driven from the page: which tile, on
	// which side of which other tile, and what to do with it.
	Target  int    `json:"target"`
	Dir     string `json:"dir"`
	Do      string `json:"do"`
	Agent   string `json:"agent"`
	URL     string `json:"url"`
	Origin  string `json:"origin"`
	Title   string `json:"title"`
	Loading bool   `json:"loading"`
	Tab     string `json:"tab"`
	// Mouse, in cells.
	Kind   string `json:"kind"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Button int    `json:"button"`
	Wheel  int    `json:"wheel"`
}

func (b *bridge) apply(msg inbound) {
	switch msg.T {
	case "voice":
		b.applyVoice(msg)
	case "git":
		b.queueGit(msg)
	case "browserAction":
		if msg.Request.Action == "open" || msg.Request.Action == "navigate" || msg.Request.Action == "new" {
			msg.Request.URL = browse.Normalize(msg.Request.URL)
		}
		if msg.Session != b.session().Browser.ID || msg.RequestID == "" {
			b.emit("feather:browser", browserReply(msg, nil, "browser session changed; try again"))
			return
		}
		if msg.Owner == "" {
			if p := b.session().Focused(); p != nil {
				msg.Owner = p.Owner()
			}
		}
		if msg.Request.Action == "open" || msg.Request.Action == "new" {
			b.session().BrowserOwner = msg.Owner
		}
		b.queueBrowser(msg)
	case "browserCancel":
		b.cancelBrowserFrame(msg)
	case "browserSelect":
		if msg.Session != b.session().Browser.ID {
			return
		}
		b.session().BrowserOwner = msg.Owner
		b.session().Dirty = true
	case "appAction":
		if msg.Session != b.session().App.ID || msg.RequestID == "" {
			b.emit("feather:app", appReply(msg, nil, "app session changed; try again"))
			return
		}
		if msg.Owner == "" {
			if p := b.session().Focused(); p != nil {
				msg.Owner = p.Owner()
			}
		}
		timeout := 15 * time.Second
		if msg.AppRequest.Action == "resume" {
			timeout = 120 * time.Second
		}
		if msg.AppRequest.Action == "wait" && msg.AppRequest.TimeoutMs > 0 {
			timeout = time.Duration(msg.AppRequest.TimeoutMs)*time.Millisecond + time.Second
		}
		select {
		case b.appQueue <- appJob{Message: msg, Manager: b.session().App, Deadline: time.Now().Add(timeout)}:
		default:
			b.emit("feather:app", appReply(msg, nil, "app queue is full"))
		}
	case "sideWidth":
		width := &b.session().Cfg.Sidebar.Width
		if msg.Do == "reset" {
			*width = b.defaultSidebarWidth
		} else {
			*width = max(16, msg.X)
		}
		for _, s := range b.sessions.All() {
			if s.Sidebar {
				s.RelayoutSoft()
			}
		}
	case "directory":
		var err error
		if msg.Do == "restart" {
			err = b.session().RestartHere(tiling.ID(msg.ID), msg.Text, msg.Confirm)
		} else {
			err = b.session().SetDirectory(msg.Text)
		}
		if err != nil {
			b.session().Say(core.Error, "%v", err)
		}
		b.emit("feather:directory", map[string]any{"ok": err == nil, "error": fmtError(err)})
	case "metrics":
		b.resize()
	case "key":
		if key, ok := toKey(msg); ok {
			b.session().OnKey(key)
		}
	case "paletteQuery":
		if msg.SessionID == b.session().ID {
			b.session().SetPaletteQuery(msg.Text)
		}
	case "paste":
		if msg.SessionID != "" {
			s := b.session()
			p := s.Pane(tiling.ID(msg.ID))
			if msg.SessionID != s.ID || p == nil || p.Generation != msg.Generation || s.Mode != core.ModeNormal && s.Mode != core.ModeScroll {
				return
			}
			s.SetFocus(p.ID)
		}
		b.session().OnPaste(msg.Text)
	case "focus":
		b.session().SetFocus(tiling.ID(msg.ID))
	case "select":
		b.selectPane(msg)
	case "overviewSelect":
		id := tiling.ID(msg.ID)
		owner := b.sessions.Owner(id)
		if owner == nil || owner.Pane(id) == nil {
			return
		}
		owner.SetFocus(id)
		if owner == b.session() && owner.Zoom {
			owner.Relayout()
		}
		for index, session := range b.sessions.All() {
			if session == owner {
				b.sessions.Select(index)
				break
			}
		}
	case "pick":
		b.session().PickIndex(msg.Index)
	case "mouse":
		if ev, ok := toMouse(msg); ok {
			b.session().OnMouse(ev)
		}
	case "scroll", "scrollTo":
		s := b.session()
		if msg.SessionID != s.ID || s.Mode.IsOverlay() {
			return
		}
		p := s.Pane(tiling.ID(msg.ID))
		if p == nil || p.Generation != msg.Generation || p.WantsMouse() && !msg.Shift {
			return
		}
		if msg.T == "scrollTo" {
			p.SetScroll(msg.Y)
		} else {
			p.ScrollBy(-msg.Y)
		}
		s.Dirty = true
	case "quit":
		b.session().Quit = true
	case "confirm":
		if pending := b.session().Confirmation; pending == nil || pending.ID != msg.ConfirmationID {
			return
		}
		if err := b.session().ConfirmPending(msg.Confirm); err != nil {
			b.session().Say(core.Error, "%v", err)
		}
	case "session":
		if msg.SessionID != "" {
			msg.Index = -1
			for index, session := range b.sessions.All() {
				if session.Browser.ID == msg.SessionID {
					msg.Index = index
					break
				}
			}
			if msg.Index < 0 {
				return
			}
		}
		switch msg.Do {
		case "new":
			newSession := b.sessions.New()
			if b.parentHWND != 0 {
				newSession.App.SetParentHWND(b.parentHWND)
			}
		case "close":
			b.sessions.Close(msg.Index)
		case "rename":
			b.sessions.Rename(msg.Index, msg.Text)
		case "move":
			for index, session := range b.sessions.All() {
				if session.Browser.ID == msg.Text {
					if msg.Dir == "after" && msg.Index > index {
						index++
					} else if msg.Dir == "before" && msg.Index < index {
						index--
					}
					b.sessions.Move(msg.Index, index)
					break
				}
			}
		default:
			b.sessions.Select(msg.Index)
		}

	case "tile":
		b.tile(msg)
	case "move":
		b.session().MoveTile(tiling.ID(msg.ID), tiling.ID(msg.Target), toDir(msg.Dir))
	case "openAt":
		b.openAt(msg)
	case "nav":
		b.session().Navigate(tiling.ID(msg.ID), msg.URL)
	case "browse":
		b.session().Browse(tiling.ID(msg.ID), msg.Do)
	case "page":
		b.session().PageInfo(tiling.ID(msg.ID), msg.URL, msg.Title, msg.Loading)
	case "side":
		b.session().SideTab = core.ParseSideTab(msg.Tab)
		b.session().Relayout()
	case "cmd":
		if action, ok := command(msg.Do); ok {
			b.session().Act(action)
		}
	case "dragStart":
		b.session().BeginDrag(tiling.ID(msg.ID), toDir(msg.Dir))
	case "dragTo":
		b.session().DragTo(msg.X, msg.Y)
	case "dragEnd":
		b.session().EndDrag()
	}
}

// tile runs one of the per-tile commands the tile's own chrome offers.
func (b *bridge) tile(msg inbound) {
	s := b.session()
	id := tiling.ID(msg.ID)
	p := s.Pane(id)
	if p == nil || msg.SessionID != "" && (msg.SessionID != s.ID || p.Generation != msg.Generation) {
		return
	}
	// Every one of these acts on the focused tile, and the tile you clicked is
	// the one you meant.
	s.SetFocus(id)
	switch msg.Do {
	case "resize":
		s.BeginDrag(id, toDir(msg.Dir))
		s.DragTo(msg.X, msg.Y)
		s.EndDrag()
	case "rename":
		name := strings.TrimSpace(msg.Text)
		if name != "" && len([]rune(name)) <= 80 {
			p.Spec.Name = name
		}
	case "live":
		p.SetScroll(0)
		if s.Mode == core.ModeScroll {
			s.Mode = core.ModeNormal
		}
	case "close":
		s.Act(core.Action{Kind: core.ActClose})
	case "restart":
		s.Act(core.Action{Kind: core.ActRestart})
	case "mark":
		s.Act(core.Action{Kind: core.ActMark})
	case "zoom":
		s.Act(core.Action{Kind: core.ActZoom})
	case "rotate":
		s.Act(core.Action{Kind: core.ActRotate})
	case "even":
		s.Act(core.Action{Kind: core.ActBalance})
	case "splitBeside":
		s.Act(core.Action{Kind: core.ActSplit, Axis: core.Beside})
	case "splitBelow":
		s.Act(core.Action{Kind: core.ActSplit, Axis: core.Below})
	}
	s.Dirty = true
}

// openAt opens a tile on a named side of another one, which is what dropping a
// launcher on a tile's edge means.
func (b *bridge) openAt(msg inbound) {
	s := b.session()
	target, dir := tiling.ID(msg.Target), toDir(msg.Dir)
	var err error
	switch {
	case msg.URL != "":
		_, err = s.OpenBrowserAt(msg.URL, target, dir)
	case msg.Agent == core.BrowserAgent:
		_, err = s.OpenBrowserAt("", target, dir)
	case msg.Do == "preset":
		err = s.RequestPreset(msg.Agent)
	default:
		var spec core.Spec
		if spec, err = s.SpecFor(msg.Agent); err == nil {
			_, err = s.OpenAt(spec, s.AgentAccent(msg.Agent), target, dir)
		}
	}
	if err != nil {
		s.Say(core.Error, "%v", err)
	}
}

// command is the small set of session-wide actions the chrome can press.
func command(name string) (core.Action, bool) {
	switch name {
	case "palette":
		return core.Action{Kind: core.ActPalette}, true
	case "help":
		return core.Action{Kind: core.ActHelp}, true
	case "prompt":
		return core.Action{Kind: core.ActPrompt}, true
	case "sidebar":
		return core.Action{Kind: core.ActSidebar}, true
	case "directory":
		return core.Action{Kind: core.ActDirectory}, true
	case "restartHere":
		return core.Action{Kind: core.ActRestartHere}, true
	case "browserHelp":
		return core.Action{Kind: core.ActBrowserHelp}, true
	case "browser":
		return core.Action{Kind: core.ActBrowser}, true
	case "layout":
		return core.Action{Kind: core.ActCycleLayout}, true
	case "even":
		return core.Action{Kind: core.ActBalance}, true
	case "markAll":
		return core.Action{Kind: core.ActMarkAll}, true
	case "welcome":
		return core.Action{Kind: core.ActWelcome}, true
	}
	return core.Action{}, false
}

func toDir(name string) tiling.Dir {
	switch name {
	case "left":
		return tiling.Left
	case "up":
		return tiling.Up
	case "down":
		return tiling.Down
	default:
		return tiling.Right
	}
}

// resize turns the window's pixel size into a grid of cells, which is the only
// unit the layout engine deals in.
func (b *bridge) resize() {
	b.metricsMu.Lock()
	cellW, cellH := b.cellW, b.cellH
	pixelW, pixelH := b.pixelW, b.pixelH
	topInset, bottomInset := b.topInset, b.bottomInset
	titleHeight, contentPadding := b.titleHeight, b.contentPadding
	railCols := b.railCols
	pad := b.session().Cfg.GUI.Padding
	if b.workspacePadding != nil {
		pad = min(max(*b.workspacePadding, 0), 64)
	}
	b.metricsMu.Unlock()

	// A webview mid-transition can report a zero-sized window. Sizing the
	// session to that collapses every pane to the minimum and costs them the
	// scrollback they were holding, so wait for a real measurement instead.
	if cellW <= 0 || cellH <= 0 || pixelW <= 0 || pixelH <= 0 {
		return
	}
	contentW, contentH := pixelW-2*pad, pixelH-topInset-bottomInset-2*pad
	if contentW <= 0 || contentH <= 0 {
		return
	}
	cols := int(float64(contentW) / cellW)
	rows := int(float64(contentH) / cellH)
	area := tiling.Rect(0, 0, max(cols, 8), max(rows, 4))
	var view *core.ViewLayout
	if topInset > 0 || bottomInset > 0 || titleHeight > 0 || contentPadding > 0 {
		if railCols <= 0 {
			railCols = 22
		}
		horizontal := int(math.Ceil(float64(contentPadding) / cellW))
		view = &core.ViewLayout{
			Left: horizontal, Right: horizontal,
			Top:        int(math.Ceil(float64(titleHeight+contentPadding) / cellH)),
			Bottom:     int(math.Ceil(float64(contentPadding) / cellH)),
			AlwaysRail: true,
			PanelGap:   int(math.Ceil(float64(max(pad, 0)) / cellW)),
			RailCols:   min(max(railCols, 4), 60),
		}
	}
	for _, s := range b.sessions.All() {
		changed := (s.ViewLayout == nil) != (view == nil)
		if s.ViewLayout != nil && view != nil {
			changed = *s.ViewLayout != *view
		}
		s.ViewLayout = nil
		if view != nil {
			next := *view
			s.ViewLayout = &next
		}
		if changed && s.Area == area {
			s.Relayout()
		}
	}
	// Every session, not only the one on screen: the others are still running
	// programs that would be startled to find the window a different shape.
	b.sessions.Resize(area)
}

// loop is the session goroutine: the only one that touches session state.
func (b *bridge) loop() {
	// Nothing can be sized until the page has measured a cell for us.
	<-b.started
	// NativeWindow is valid after WebView startup, rather than before app.Run.
	if b.window != nil {
		if ptr := b.window.NativeWindow(); ptr != nil {
			b.parentHWND = uintptr(ptr)
			for _, session := range b.sessions.All() {
				session.App.SetParentHWND(b.parentHWND)
			}
		}
	}
	// The page has measured a cell, so the grid can be sized before anything is
	// opened into it and no pty ever starts at the wrong size.
	b.resize()
	if err := b.seed(); err != nil {
		// On screen for whoever is looking at the window, and on stderr for
		// whoever started it from a console.
		log.Printf("feather: %v", err)
		b.emit("feather:fatal", err.Error())
		return
	}
	b.push()
	b.sessions.Clean()

	beat := time.NewTicker(time.Second)
	defer beat.Stop()
	throttle := time.NewTimer(time.Hour)
	defer throttle.Stop()

	lastPush := time.Now()
	urgent := false
	for {
		if b.sessions.Quitting() {
			if b.app != nil {
				b.app.Quit()
			}
			return
		}
		if delay, needed := b.pushDelay(lastPush, urgent); needed && delay == 0 {
			withState := urgent || time.Since(b.lastState) >= metadataFrame
			b.flush(withState)
			if withState {
				b.sessions.Clean()
				urgent = false
			}
			lastPush = time.Now()
		}

		var waking <-chan time.Time
		if delay, needed := b.pushDelay(lastPush, urgent); needed {
			throttle.Reset(delay)
			waking = throttle.C
		}

		select {
		case fn := <-b.commands:
			fn()
			urgent = true
		case <-b.notifier.Wake:
			b.sessions.Wake()
		case info := <-b.notifier.Exits:
			b.sessions.Exit(info)
			urgent = true
		case <-beat.C:
			b.sessions.Tick()
			urgent = true
		case <-waking:
		}

		// Take whatever else is already waiting, so one push covers it all.
		deadline := time.Now().Add(frame / 2)
	drain:
		for range 128 {
			if time.Now().After(deadline) {
				break
			}
			select {
			case fn := <-b.commands:
				fn()
				urgent = true
			case <-b.notifier.Wake:
				b.sessions.Wake()
			case info := <-b.notifier.Exits:
				b.sessions.Exit(info)
				urgent = true
			default:
				break drain
			}
		}
	}
}

func (b *bridge) pushDelay(lastPush time.Time, urgent bool) (time.Duration, bool) {
	pending := b.hasPending()
	if !pending && !b.sessions.Dirty() {
		return 0, false
	}
	delay := max(frame-time.Since(lastPush), 0)
	if !pending && !urgent {
		delay = max(delay, metadataFrame-time.Since(b.lastState))
	}
	return delay, true
}

func (b *bridge) hasPending() bool {
	b.outMu.Lock()
	defer b.outMu.Unlock()
	return len(b.pending) > 0
}

func (b *bridge) emit(name string, data any) {
	if b.emitEvent != nil {
		b.emitEvent(name, data)
	} else if b.app != nil {
		b.app.Event.Emit(name, data)
	}
}

// push sends the page everything it needs to draw one frame: the geometry
// first, then the bytes that arrived under it.
//
// The order matters more than it looks. A resize happens here — Go tells the
// pty about it — and ConPTY answers by redrawing the whole screen. If those
// bytes reached the page before the state that carries the new size, the page
// would paint a full-width redraw into a terminal still at the old width and
// then reflow the result, which cost the pane most of its history every time
// the window was resized.
func (b *bridge) push() {
	b.flush(true)
}

func (b *bridge) flush(withState bool) {
	b.outMu.Lock()
	pending := b.pending
	generations := make(map[tiling.ID]uint64, len(pending))
	ends := make(map[tiling.ID]uint64, len(pending))
	viewer := ""
	for id := range pending {
		generations[id] = b.generations[id]
		if f := b.output; f != nil && !f.stopped {
			viewer = f.viewer
			if stream := f.streams[id]; stream != nil {
				stream.sent += uint64(len(pending[id]))
				ends[id] = stream.sent
			}
		}
	}
	b.pending = map[tiling.ID][]byte{}
	b.outMu.Unlock()

	if withState {
		b.emit("feather:state", b.state())
		b.lastState = time.Now()
	}
	for id, data := range pending {
		owner := b.sessions.Owner(id)
		if owner == nil {
			continue
		}
		p := owner.Pane(id)
		if p == nil || p.Generation != generations[id] {
			continue
		}
		b.emit("feather:data", dataOut{
			ID: int(id), Generation: p.Generation,
			Base64: base64.StdEncoding.EncodeToString(data),
			Viewer: viewer, End: ends[id],
		})
	}
}

type dataOut struct {
	Viewer     string `json:"viewer,omitempty"`
	End        uint64 `json:"end,omitempty"`
	Generation uint64 `json:"generation"`
	ID         int    `json:"id"`
	Base64     string `json:"b64"`
}

// ---------------------------------------------------------------------------
// Input translation
// ---------------------------------------------------------------------------

// namedKeys maps the browser's KeyboardEvent.key values onto ultraviolet's key
// codes. Anything not here is a printable character and travels as its text.
var namedKeys = map[string]rune{
	"Enter":      uv.KeyEnter,
	"Tab":        uv.KeyTab,
	"Backspace":  uv.KeyBackspace,
	"Escape":     uv.KeyEscape,
	"Delete":     uv.KeyDelete,
	"Insert":     uv.KeyInsert,
	"Home":       uv.KeyHome,
	"End":        uv.KeyEnd,
	"PageUp":     uv.KeyPgUp,
	"PageDown":   uv.KeyPgDown,
	"ArrowUp":    uv.KeyUp,
	"ArrowDown":  uv.KeyDown,
	"ArrowLeft":  uv.KeyLeft,
	"ArrowRight": uv.KeyRight,
	" ":          uv.KeySpace,
	"F1":         uv.KeyF1,
	"F2":         uv.KeyF2,
	"F3":         uv.KeyF3,
	"F4":         uv.KeyF4,
	"F5":         uv.KeyF5,
	"F6":         uv.KeyF6,
	"F7":         uv.KeyF7,
	"F8":         uv.KeyF8,
	"F9":         uv.KeyF9,
	"F10":        uv.KeyF10,
	"F11":        uv.KeyF11,
	"F12":        uv.KeyF12,
}

// toKey rebuilds a key event the session can route. The shape has to match what
// the terminal frontend produces exactly, because both end up in the same
// keymap and then in the same emulator.
func toKey(msg inbound) (uv.KeyPressEvent, bool) {
	if msg.Key == "" {
		return uv.KeyPressEvent{}, false
	}
	var mod uv.KeyMod
	if msg.Ctrl {
		mod |= uv.ModCtrl
	}
	if msg.Alt {
		mod |= uv.ModAlt
	}
	if msg.Shift {
		mod |= uv.ModShift
	}
	if msg.Meta {
		mod |= uv.ModMeta
	}

	if code, ok := namedKeys[msg.Key]; ok {
		key := uv.KeyPressEvent{Code: code, Mod: mod}
		if code == uv.KeySpace && mod&^uv.ModShift == 0 {
			key.Text = " "
		}
		return key, true
	}

	runes := []rune(msg.Key)
	if len(runes) != 1 {
		// A dead key, a modifier on its own, or something exotic. Nothing the
		// session can do with it.
		return uv.KeyPressEvent{}, false
	}
	r := runes[0]
	key := uv.KeyPressEvent{Code: lowerRune(r), Mod: mod}
	if r != lowerRune(r) {
		key.ShiftedCode = r
	}
	// Text is what makes it printable; a control or alt chord is a command, not
	// something to type.
	if !msg.Ctrl && !msg.Alt && !msg.Meta {
		key.Text = string(r)
	}
	return key, true
}

func lowerRune(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r - 'A' + 'a'
	}
	return r
}

func toMouse(msg inbound) (uv.MouseEvent, bool) {
	m := uv.Mouse{X: msg.X, Y: msg.Y}
	if msg.Ctrl {
		m.Mod |= uv.ModCtrl
	}
	if msg.Alt {
		m.Mod |= uv.ModAlt
	}
	if msg.Shift {
		m.Mod |= uv.ModShift
	}

	switch msg.Kind {
	case "down", "up", "move":
		switch msg.Button {
		case 0:
			m.Button = uv.MouseLeft
		case 1:
			m.Button = uv.MouseMiddle
		case 2:
			m.Button = uv.MouseRight
		default:
			m.Button = uv.MouseNone
		}
	}

	switch msg.Kind {
	case "down":
		return uv.MouseClickEvent(m), true
	case "up":
		return uv.MouseReleaseEvent(m), true
	case "move":
		return uv.MouseMotionEvent(m), true
	case "wheel":
		m.Button = uv.MouseWheelDown
		if msg.Wheel < 0 {
			m.Button = uv.MouseWheelUp
		}
		return uv.MouseWheelEvent(m), true
	}
	return nil, false
}

// ---------------------------------------------------------------------------
// Colours
// ---------------------------------------------------------------------------

func rgba(c color.RGBA) application.RGBA {
	return application.RGBA{Red: c.R, Green: c.G, Blue: c.B, Alpha: 0xff}
}

// shade multiplies a colour toward black, for the tones the theme does not
// name: the window behind the cards, and the hairline between them.
func shade(c color.RGBA, factor float64) color.RGBA {
	scale := func(v uint8) uint8 { return uint8(float64(v) * factor) }
	return color.RGBA{R: scale(c.R), G: scale(c.G), B: scale(c.B), A: 0xff}
}

var hexCache sync.Map

// hex renders a colour the way CSS wants it. It matches config.Hex exactly
// but avoids fmt.Sprintf's formatting machinery: snapshots call it for every
// pane, chip and sidebar row on every frame.
func hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	key := uint32(r>>8)<<16 | uint32(g>>8)<<8 | uint32(b>>8)
	if v, ok := hexCache.Load(key); ok {
		return v.(string)
	}
	const digits = "0123456789abcdef"
	var buf [7]byte
	buf[0] = '#'
	buf[1], buf[2] = digits[r>>12&0xf], digits[r>>8&0xf]
	buf[3], buf[4] = digits[g>>12&0xf], digits[g>>8&0xf]
	buf[5], buf[6] = digits[b>>12&0xf], digits[b>>8&0xf]
	s := string(buf[:])
	hexCache.Store(key, s)
	return s
}

type browserJob struct {
	Message  inbound
	Manager  *browse.Manager
	Deadline time.Time
	frame    *browserFrameRequest
}

func browserReply(msg inbound, value any, message string) map[string]any {
	return map[string]any{"session": msg.Session, "requestId": msg.RequestID, "owner": msg.Owner, "tab": msg.Request.Tab, "action": msg.Request.Action, "value": value, "error": message}
}

func (b *bridge) browserLoop() {
	runBrowserQueue(b.browserQueue, b.runBrowserJob, func(job browserJob) {
		b.finishBrowserFrame(job)
		b.emit("feather:browser", browserReply(job.Message, nil, "browser action queue is full"))
	})
}

func (b *bridge) runBrowserJob(job browserJob) {
	var ctx context.Context
	var cancel context.CancelFunc
	if job.frame != nil {
		ctx, cancel = job.frame.ctx, func() { b.finishBrowserFrame(job) }
	} else {
		ctx, cancel = context.WithDeadline(context.Background(), job.Deadline)
	}
	defer cancel()
	var value any
	var err error
	switch job.Message.Request.Action {
	case "text", "key", "pointer", "scroll":
		value, err = job.Manager.DoInput(ctx, job.Message.Owner, job.Message.Request)
	default:
		value, err = job.Manager.Do(ctx, job.Message.Owner, job.Message.Request)
	}
	b.emit("feather:browser", browserReply(job.Message, value, fmtError(err)))
	b.notifier.Wakeup()
}

type appJob struct {
	Message  inbound
	Manager  *apphost.Manager
	Deadline time.Time
}

func appReply(msg inbound, value any, message string) map[string]any {
	return map[string]any{"session": msg.Session, "requestId": msg.RequestID, "owner": msg.Owner, "app": msg.AppRequest.App, "action": msg.AppRequest.Action, "value": value, "error": message}
}

// Route work into ordered per-app lanes. Frame capture has a separate lane:
// neither an inspection in another app nor a slow frame can hold up input.
func (b *bridge) appLoop() {
	runAppQueue(b.appQueue, b.runAppJob, func(job appJob) {
		b.emit("feather:app", appReply(job.Message, nil, "app action queue is full"))
	})
}
func (b *bridge) runAppJob(job appJob) {
	ctx, cancel := context.WithDeadline(context.Background(), job.Deadline)
	var value any
	var err error
	req := job.Message.AppRequest
	if !appViewerAction(req.Action) {
		err = errors.New("this action is unavailable through App Lab's preview")
	} else if appViewerNeedsWindow(req.Action) && (req.App == "" || req.Window == 0) {
		err = errors.New("app input requires a selected preview and its window")
	} else if req.Action == "preview" {
		value, err = job.Manager.PreparePreview(job.Message.Owner, req, job.Message.Origin)
	} else {
		req.UserInput = true
		value, err = job.Manager.Do(ctx, job.Message.Owner, req)
	}
	cancel()
	b.emit("feather:app", appReply(job.Message, value, fmtError(err)))
	if m, ok := value.(map[string]any); ok && m["closed"] != nil {
		appMgr := job.Manager
		b.commands <- func() {
			for _, s := range b.sessions.All() {
				if s.App == appMgr {
					// Keep the viewer open after the last app closes.
					s.Dirty = true
					break
				}
			}
			b.push()
		}
	}
	b.notifier.Wakeup()
}

func appViewerAction(action string) bool {
	switch action {
	case "preview", "frame", "list", "pointer", "move", "type", "key", "scroll", "resize", "desktop", "sessions", "resume", "rename-session", "delete-session", "close", "cancel-close", "desktop-theme":
		return true
	}
	return false
}

func appViewerNeedsWindow(action string) bool {
	switch action {
	case "pointer", "move", "type", "key", "scroll", "resize", "close", "cancel-close", "desktop-theme":
		return true
	}
	return false
}

func fmtError(err error) string {
	if err != nil {
		return err.Error()
	}
	return ""
}
