package gui

import (
	"github.com/Rias216/feather/internal/browse"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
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
