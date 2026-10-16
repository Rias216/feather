package gui

import (
	"github.com/Rias216/feather/internal/browse"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"path/filepath"
	"testing"
)

func TestBackgroundFramesPreserveSelectedTab(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	s := sessions.Active()
	b := &bridge{sessions: sessions, browserQueue: make(chan browserJob, 8)}
	b.apply(inbound{T: "browserSelect", Session: s.Browser.ID, Owner: "Birch"})
	for _, action := range []string{"frame", "resize", "pointer"} {
		b.apply(inbound{T: "browserAction", Session: s.Browser.ID, RequestID: action, Owner: "Atlas", Request: browse.Request{Action: action}})
		if s.BrowserOwner != "Birch" {
			t.Fatalf("%s changed selected tab", action)
		}
	}
	b.apply(inbound{T: "browserAction", Session: s.Browser.ID, RequestID: "open", Owner: "Atlas", Request: browse.Request{Action: "open"}})
	if s.BrowserOwner != "Atlas" {
		t.Fatal("explicit open did not select owner")
	}
}

func TestBrowserQueuePreservesSessionOwnership(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	first := sessions.Active()
	first.Browser.Register("Atlas", "Atlas")
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	b := &bridge{sessions: sessions, notifier: core.NewNotifier(), browserQueue: make(chan browserJob, 1)}
	b.apply(inbound{T: "browserAction", Session: first.Browser.ID, RequestID: "frame", Owner: "Atlas", Request: browse.Request{Action: "frame"}})
	sessions.New()
	var result map[string]any
	b.emitEvent = func(name string, data any) {
		if name == "feather:browser" {
			result = data.(map[string]any)
		}
	}
	close(b.browserQueue)
	b.browserLoop()
	if result == nil || result["owner"] != "Atlas" || result["session"] != first.Browser.ID || result["requestId"] != "frame" || result["error"] != "" {
		t.Fatalf("queued result = %+v", result)
	}
}

func TestBrowserQueueFailureIdentifiesAction(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	b := &bridge{sessions: sessions, browserQueue: make(chan browserJob)}
	var result map[string]any
	b.emitEvent = func(name string, data any) {
		if name == "feather:browser" {
			result = data.(map[string]any)
		}
	}
	b.apply(inbound{T: "browserAction", Session: b.session().Browser.ID, RequestID: "frame", Owner: "Atlas", Request: browse.Request{Action: "frame", Tab: "t1"}})
	if result == nil || result["action"] != "frame" || result["owner"] != "Atlas" || result["tab"] != "t1" || result["requestId"] != "frame" || result["session"] != b.session().Browser.ID || result["error"] == "" {
		t.Fatalf("queue failure = %+v", result)
	}
	if len(b.browserFrames) != 0 {
		t.Fatal("a rejected frame retained cancellation state")
	}
}

func TestBrowserRejectsStaleSession(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	b := &bridge{sessions: sessions, browserQueue: make(chan browserJob, 1)}
	var result map[string]any
	b.emitEvent = func(_ string, data any) { result = data.(map[string]any) }
	b.apply(inbound{T: "browserAction", Session: "stale", RequestID: "r1", Owner: "Atlas", Request: browse.Request{Action: "open", Tab: "t1"}})
	if len(b.browserQueue) != 0 || result["session"] != "stale" || result["error"] == "" || b.session().BrowserOwner != "" {
		t.Fatalf("stale request = %+v", result)
	}
}

func TestBrowserApplicationQueueFailure(t *testing.T) {
	b := &bridge{commands: make(chan func())}
	var result map[string]any
	b.emitEvent = func(_ string, data any) { result = data.(map[string]any) }
	b.onMessage(nil, `{"t":"browserAction","session":"b1","requestId":"r1","owner":"Atlas","request":{"action":"frame","tab":"t1"}}`, nil)
	if result["session"] != "b1" || result["tab"] != "t1" || result["requestId"] != "r1" || result["error"] != "application queue is full" {
		t.Fatalf("queue result = %+v", result)
	}
}

func TestBrowserWidthDragIsSeparate(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	b := &bridge{sessions: sessions}
	s := b.session()
	width := s.Cfg.Sidebar.Width
	s.SideTab = core.SideBrowser
	b.apply(inbound{T: "sideWidth", X: 120})
	if s.BrowserWidth != 120 || s.Cfg.Sidebar.Width != width {
		t.Fatal("browser drag changed ordinary sidebar width")
	}
}
