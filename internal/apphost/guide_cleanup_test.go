package apphost

import (
	"os"
	"path/filepath"
	"testing"
)

// The guide must be ready before Register hands its path to a child, reused
// for later panes, and removed with the manager.
func TestGuideTempDirCleanedOnClose(t *testing.T) {
	m := NewManager()
	t.Cleanup(m.Close)
	if m.GuidePath != "" {
		t.Fatal("NewManager materialized the guide before any child registered")
	}
	env := m.Register("first", "first")
	path := env["FEATHER_APP_GUIDE"]
	if path == "" || path != m.GuidePath {
		t.Fatal("Register did not return the guide path")
	}
	dir := filepath.Dir(path)
	if data, err := os.ReadFile(path); err != nil || string(data) != Guide {
		t.Fatalf("guide contents missing or incorrect: %v", err)
	}
	if next := m.Register("second", "second")["FEATHER_APP_GUIDE"]; next != path {
		t.Fatal("Register did not reuse the existing guide")
	}
	m.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("guide temp dir leaked: %s (stat err=%v)", dir, err)
	}
	// Second Close must be harmless (Session.Shutdown paths may repeat it).
	m.Close()
	if env := m.Register("late", "late"); env != nil {
		t.Fatal("Register accepted a child after Close")
	}
}

func TestUnusedManagerCloseDoesNotCreateGuide(t *testing.T) {
	m := NewManager()
	m.Close()
	if m.GuidePath != "" {
		t.Fatal("unused manager created a guide")
	}
}
