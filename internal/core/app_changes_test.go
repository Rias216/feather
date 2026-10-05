package core

import (
	"sync"
	"testing"

	"github.com/Rias216/feather/internal/config"
)

func TestAppWorkersDeferSessionChangesUntilWake(t *testing.T) {
	cfg := config.Defaults()
	cfg.Sidebar.Open = false
	s := NewSession(cfg, NewNotifier())
	defer s.Shutdown()
	var workers sync.WaitGroup
	for range 20 {
		workers.Go(func() { s.App.OnChange("worker", "attach") })
	}
	workers.Wait()
	s.App.OnChange("latest", "launch")
	if s.Sidebar || s.SideTab != SideTiles || s.AppOwner != "" {
		t.Fatal("app worker mutated session state")
	}
	s.OnWake()
	if s.AppOwner != "latest" || s.appChanged.Load() || s.appOpened.Load() != nil {
		t.Fatal("wake did not consume the latest app update")
	}
	// The launcher remains usable even if the app exits before this wake.
	if !s.Sidebar || s.SideTab != SideApp {
		t.Fatal("empty Lab hid its launcher")
	}
}

func TestClosingLastAppKeepsLabLauncherReachable(t *testing.T) {
	for _, event := range []string{"wake", "tick"} {
		t.Run(event, func(t *testing.T) {
			cfg := config.Defaults()
			cfg.Sidebar.Open = false
			s := NewSession(cfg, NewNotifier())
			defer s.Shutdown()
			s.Sidebar, s.SideTab = true, SideApp
			s.App.OnChange("owner", "close")
			if event == "wake" {
				s.OnWake()
			} else {
				s.OnTick()
			}
			if !s.Sidebar || s.SideTab != SideApp {
				t.Fatal("closing the last app removed the selected Lab view")
			}
		})
	}
}
