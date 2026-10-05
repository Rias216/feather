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
	// The app has already gone by the time we wake: never leave a stale APP view.
	if s.Sidebar || s.SideTab != SideTiles {
		t.Fatal("empty app registry left its sidebar open")
	}
}
