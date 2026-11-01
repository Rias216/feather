package gui

import (
	"testing"
	"time"

	"github.com/Rias216/feather/internal/apphost"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
)

func TestAppSelectionAndWidth(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	s := sessions.Active()
	b := &bridge{sessions: sessions, appQueue: make(chan appJob, 8)}

	b.apply(inbound{T: "appSelect", Session: s.App.ID, Owner: "AgentAlpha", App: "a1"})
	if s.AppOwner != "" {
		t.Fatal("preview selection changed agent ownership")
	}

	width := s.Cfg.Sidebar.Width
	s.SideTab = core.SideApp
	b.apply(inbound{T: "sideWidth", X: 115})
	if s.AppWidth != 115 || s.Cfg.Sidebar.Width != width {
		t.Fatalf("app drag width mismatch: AppWidth=%d, Sidebar.Width=%d", s.AppWidth, s.Cfg.Sidebar.Width)
	}
}

func TestAppQueuePreservesSessionOwnership(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	first := sessions.Active()
	first.App.Register("AgentAlpha", "AgentAlpha")

	b := &bridge{sessions: sessions, notifier: core.NewNotifier(), appQueue: make(chan appJob, 1)}
	b.apply(inbound{T: "appAction", Session: first.App.ID, RequestID: "list-1", Owner: "AgentAlpha", AppRequest: apphost.Request{Action: "list"}})

	var result map[string]any
	b.emitEvent = func(name string, data any) {
		if name == "feather:app" {
			result = data.(map[string]any)
		}
	}
	close(b.appQueue)
	b.appLoop()

	if result == nil || result["owner"] != "AgentAlpha" || result["session"] != first.App.ID || result["requestId"] != "list-1" || result["error"] != "" {
		t.Fatalf("app result mismatch: %+v", result)
	}
}

func TestAppRejectsStaleSession(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	b := &bridge{sessions: sessions, appQueue: make(chan appJob, 1)}
	var result map[string]any
	b.emitEvent = func(_ string, data any) { result = data.(map[string]any) }
	b.apply(inbound{T: "appAction", Session: "stale-session", RequestID: "req-1", Owner: "AgentAlpha", AppRequest: apphost.Request{Action: "list"}})

	if len(b.appQueue) != 0 || result["session"] != "stale-session" || result["error"] == "" {
		t.Fatalf("expected rejection of stale app session: %+v", result)
	}
}

func TestAppApplicationQueueFailure(t *testing.T) {
	b := &bridge{commands: make(chan func())}
	var result map[string]any
	b.emitEvent = func(_ string, data any) { result = data.(map[string]any) }
	b.onMessage(nil, `{"t":"appAction","session":"app1","requestId":"req-1","owner":"AgentAlpha","appRequest":{"action":"list"}}`, nil)

	if result["session"] != "app1" || result["requestId"] != "req-1" || result["error"] != "application queue is full" {
		t.Fatalf("expected queue full error: %+v", result)
	}
}

func TestAppSidebarClosesWhenAgentExits(t *testing.T) {
	cfg := config.Defaults()
	cfg.Sidebar.Open = false
	sessions := core.NewSessions(cfg, core.NewNotifier())
	defer sessions.Shutdown()

	s := sessions.Active()
	id, err := s.Open(core.Spec{Label: "agent", Argv: []string{"cmd.exe"}}, nil, nil)
	if err != nil {
		t.Fatalf("failed to open pane: %v", err)
	}

	s.Sidebar = true
	s.SideTab = core.SideApp

	// Close the agent pane
	s.Close(id)

	if s.SideTab == core.SideApp {
		t.Fatalf("expected SideTab to revert from SideApp, but got %v", s.SideTab)
	}
	if s.Sidebar {
		t.Fatalf("expected Sidebar to close when agent exits, but it stayed open")
	}
}

func TestAppViewerRejectsControlActions(t *testing.T) {
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	defer sessions.Shutdown()
	s := sessions.Active()
	s.App.Register("agent", "agent")
	b := &bridge{sessions: sessions, notifier: core.NewNotifier(), commands: make(chan func(), 8)}
	var result map[string]any
	b.emitEvent = func(_ string, value any) { result = value.(map[string]any) }
	for _, action := range []string{"launch", "attach", "close", "force-close", "select", "pointer", "key", "type", "click", "resize", "inspect", "import", "export"} {
		b.runAppJob(appJob{Manager: s.App, Message: inbound{T: "appAction", Session: s.App.ID, Owner: "agent", RequestID: "viewer", AppRequest: apphost.Request{Action: action}}, Deadline: time.Now().Add(time.Second)})
		if result == nil || result["error"] == "" {
			t.Fatal("viewer allowed control action", action, result)
		}
	}
}
