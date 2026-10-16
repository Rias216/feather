package browse

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGuideCreatedOnRegisterAndCleanedOnClose(t *testing.T) {
	m := NewManager()
	t.Cleanup(m.Close)
	if m.GuidePath != "" {
		t.Fatal("NewManager materialized the guide before any child registered")
	}
	path := m.Register("first", "first")["FEATHER_BROWSER_GUIDE"]
	if path == "" || path != m.GuidePath {
		t.Fatal("Register did not return the guide path")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != Guide {
		t.Fatalf("guide contents missing or incorrect: %v", err)
	}
	if next := m.Register("second", "second")["FEATHER_BROWSER_GUIDE"]; next != path {
		t.Fatal("Register did not reuse the existing guide")
	}
	m.Close()
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("guide directory leaked after Close: %v", err)
	}
	if env := m.Register("late", "late"); env != nil {
		t.Fatal("Register accepted a child after Close")
	}
	m.Close()
}

func TestUnusedManagerCloseDoesNotCreateGuide(t *testing.T) {
	m := NewManager()
	m.Close()
	if m.GuidePath != "" {
		t.Fatal("unused manager created a guide")
	}
}
