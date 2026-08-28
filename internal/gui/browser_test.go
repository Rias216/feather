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
	b.apply(inbound{T: "browserSelect", Owner: "Birch"})
	for _, action := range []string{"frame", "resize", "pointer"} {
		b.apply(inbound{T: "browserAction", Owner: "Atlas", Request: browse.Request{Action: action}})
		if s.BrowserOwner != "Birch" {
			t.Fatalf("%s changed selected tab", action)
		}
	}
	b.apply(inbound{T: "browserAction", Owner: "Atlas", Request: browse.Request{Action: "open"}})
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
	b.apply(inbound{T: "browserAction", Owner: "Atlas", Request: browse.Request{Action: "frame"}})
	sessions.New()
	var result map[string]any
	b.emitEvent = func(name string, data any) {
		if name == "feather:browser" {
			result = data.(map[string]any)
		}
	}
	close(b.browserQueue)
	b.browserLoop()
	if result == nil || result["owner"] != "Atlas" || result["error"] != "" {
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
	b.apply(inbound{T: "browserAction", Owner: "Atlas", Request: browse.Request{Action: "frame"}})
	if result == nil || result["action"] != "frame" || result["owner"] != "Atlas" || result["error"] == "" {
		t.Fatalf("queue failure = %+v", result)
	}
}
