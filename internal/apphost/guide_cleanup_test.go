package apphost

import (
	"os"
	"path/filepath"
	"testing"
)

// Regression test for the %TEMP%/feather-app-guide-* leak: NewManager creates
// one temp dir holding APP.md; Close must remove it (mirroring
// browse.Manager.Close which already removes its feather-guide-* dir).
func TestGuideTempDirCleanedOnClose(t *testing.T) {
	m := NewManager()
	if m.GuidePath == "" {
		t.Skip("guide path not created on this platform")
	}
	dir := filepath.Dir(m.GuidePath)
	if _, err := os.Stat(m.GuidePath); err != nil {
		t.Fatalf("guide file missing: %v", err)
	}
	m.Close()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("guide temp dir leaked: %s (stat err=%v)", dir, err)
	}
	// Second Close must be harmless (Session.Shutdown paths may repeat it).
	m.Close()
}
